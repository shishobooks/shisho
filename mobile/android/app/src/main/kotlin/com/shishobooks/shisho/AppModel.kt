package com.shishobooks.shisho

import android.content.ComponentName
import android.content.Context
import android.os.Build
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import androidx.work.WorkManager
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.SignInResponse
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.AccountMatch
import com.shishobooks.shisho.core.AccountStore
import com.shishobooks.shisho.core.AccountSwitching
import com.shishobooks.shisho.core.PrimaryAction
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.ApiError
import com.shishobooks.shisho.core.AppProtocol
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.CalendarCacheKey
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.ConnectionRules
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.CredentialNotKept
import com.shishobooks.shisho.core.Diagnostics
import com.shishobooks.shisho.core.DownloadNetwork
import com.shishobooks.shisho.core.FeedProgress
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.LibraryChoice
import com.shishobooks.shisho.core.LibraryFilter
import com.shishobooks.shisho.core.OpenBookSyncRules
import com.shishobooks.shisho.core.PasswordReset
import com.shishobooks.shisho.core.PlayerSettings
import com.shishobooks.shisho.core.ReadingChange
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.ServerAddress
import com.shishobooks.shisho.core.ServerAddresses
import com.shishobooks.shisho.core.ShownAddress
import com.shishobooks.shisho.core.SignOutRules
import com.shishobooks.shisho.core.SyncRunner
import com.shishobooks.shisho.core.TabNavigation
import com.shishobooks.shisho.core.clearRecent
import com.shishobooks.shisho.core.coverKeys
import com.shishobooks.shisho.core.defaultLibrary
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.dismissJournalNotes
import com.shishobooks.shisho.core.downloadingFirstCopy
import com.shishobooks.shisho.core.noteOpened
import com.shishobooks.shisho.core.nowSeconds
import com.shishobooks.shisho.core.pendingCount
import com.shishobooks.shisho.core.readingFile
import com.shishobooks.shisho.core.reconcileAccess
import com.shishobooks.shisho.core.recordChange
import com.shishobooks.shisho.core.saveCalendar
import com.shishobooks.shisho.core.sendableCount
import com.shishobooks.shisho.core.titles
import com.shishobooks.shisho.player.Playback
import com.shishobooks.shisho.player.PlaybackService
import com.shishobooks.shisho.reader.OpenReader
import com.shishobooks.shisho.reader.PageReaderModel
import com.shishobooks.shisho.reader.ReaderModel
import com.shishobooks.shisho.reader.ReaderPagePool
import com.shishobooks.shisho.reader.ReaderShared
import com.shishobooks.shisho.reader.readsAsFont
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.util.UUID
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Duration.Companion.seconds

/** What the last sync found, shown above the Library until the next one finishes. */
sealed interface SyncStatus {
    data object Idle : SyncStatus

    /**
     * The device has no network, or the server couldn't be reached; the copy
     * on the device still works.
     */
    data object Offline : SyncStatus

    /** It failed, and error says why. serverVersion is the account's. */
    data class Failed(val error: Throwable, val serverVersion: String) : SyncStatus
}

/** How a fetch of a Calendar copy (AppModel.fetchCalendar) went. */
enum class CalendarFetch {
    /** The copy is saved, and the screen's observation shows it. */
    Fetched,

    /** The server can't be reached: the screen shows the copy kept, or this device's reading alone. */
    Offline,

    /** A sync is running; ask again once it ends. */
    AfterSync,

    /** The server didn't answer with it; the copy kept stays. */
    Failed,
}

/** Why a sign-in didn't open its account. */
sealed class SignInProblem(cause: Throwable? = null) : Exception(cause) {
    class Address(val problem: ServerAddress.Problem) : SignInProblem()
    class Refused(val error: ApiError) : SignInProblem(error)

    /** Add Server was closed first. */
    class Canceled : SignInProblem()

    /** Another sign-in to this server opened its account first. */
    class Overtaken : SignInProblem()

    /** The sign-in couldn't be kept on this device. */
    class NotSaved : SignInProblem()

    /** The new password to replace a temporary one with can't be sent as it is. */
    class NewPassword(val problem: PasswordReset.Problem) : SignInProblem()

    /**
     * The password is a temporary one an admin set, which signs in only once
     * it's replaced: the screen asks for a new one. It's never shown.
     */
    class NeedsNewPassword : SignInProblem()

    /** The account's storage couldn't be opened. */
    class Storage(cause: Throwable) : SignInProblem(cause)
}

/**
 * A Server Address the sign-in screen's sign-in could be added to an account
 * already on this device as, rather than signing in to make another.
 */
data class AddressOffer(val account: Account, val address: String)

/** What adding a Server Address to the account showing did. */
sealed interface AddressAdded {
    /** It answered as the account's server, and was saved. */
    data object Saved : AddressAdded

    /** It didn't answer, and was saved anyway, to use whenever it does. */
    data object SavedUnreachable : AddressAdded

    /** It's another Shisho server's, so it wasn't saved. */
    data object Refused : AddressAdded

    /** The account has it already. */
    data object Duplicate : AddressAdded

    /** What was typed isn't an address the app can use. */
    data class Invalid(val problem: ServerAddress.Problem) : AddressAdded
}

/**
 * The app's one model: which account shows, how it syncs, and where the user
 * is in it. Everything on it runs on the main thread.
 */
class AppModel(private val context: Context, opensPrimary: Boolean = false) {
    private val scope = MainScope()

    /** The app's own scope, for work that outlives a screen, as closing what it opened. */
    val appScope: CoroutineScope get() = scope
    private val settings = PreferenceSettings(context.getSharedPreferences("settings", Context.MODE_PRIVATE))
    private val credentials = KeystoreCredentials(context)
    private val diagnostics = Diagnostics(context.filesDir.resolve("diagnostics"))
    private val accounts = AccountStore(
        context.filesDir.resolve("accounts"), credentials, settings,
        inBackground = { work -> scope.launch(Dispatchers.IO) { work() } },
        log = { log(Diagnostics.Category.App, it) },
    )
    val installation: Installation = installation(context, settings)

    private fun log(category: Diagnostics.Category, message: String) {
        scope.launch(Dispatchers.IO) { diagnostics.log(category, message) }
    }

    /** Notes which control sent the player what, as lock screens, cars, and headphones differ. */
    fun logControl(message: String) = log(Diagnostics.Category.Player, message)

    // Listening and Downloads

    /** The app's one player, which the account showing plays through. */
    private val playerSettings = PlayerSettings(settings)
    val playback = Playback(context, playerSettings)

    /** The Download settings, for every account on this device. */
    val downloadSettings = DownloadSettings(settings)

    private val shared = SessionContext(
        context, installation, playback, settings, downloadSettings,
        chapterName = { index, title -> title ?: context.getString(R.string.chapter_n, index + 1) },
        logSync = { log(Diagnostics.Category.Sync, it) },
        logPlayer = { log(Diagnostics.Category.Player, it) },
        logDownloads = { log(Diagnostics.Category.Downloads, it) },
    )

    /** A chapter's name: its own, or "Chapter N" for one with none. */
    fun chapterName(index: Int, title: String?): String = shared.chapterName(index, title)

    /** Now Playing's bar spans the whole book instead of the chapter; tapping the time left switches it. */
    var scrubsWholeBook by mutableStateOf(playerSettings.scrubsWholeBook)
        private set

    fun toggleScrubsWholeBook() {
        scrubsWholeBook = !scrubsWholeBook
        playerSettings.scrubsWholeBook = scrubsWholeBook
    }

    /** Now Playing is open over the tabs. */
    var showingPlayer by mutableStateOf(false)
        private set

    /** Opens or closes Now Playing. */
    fun showPlayer(shown: Boolean) {
        if (shown == showingPlayer) return
        showingPlayer = shown
        playerOnScreenChanged()
    }

    /**
     * When a reader or Now Playing opened, or the app came back in front
     * with one open: the syncs on OpenBookSyncRules' schedule count from it.
     */
    private var bookOpenedAt: Double? = null
    private var openBookSyncs: Job? = null

    private val bookOpen: Boolean get() = reader != null || showingPlayer

    /** Audio was playing as the app went to the background, so coming back opens Now Playing. */
    private var playingInBackground = false

    /** Tells the player whether Now Playing is on screen, where its offers show. */
    private fun playerOnScreenChanged() {
        session?.player?.onScreen = showingPlayer && foreground
        bookOpenChanged()
    }

    /**
     * While a reader or Now Playing is open with the app in front, syncs on
     * OpenBookSyncRules' schedule, so a place another device sends arrives
     * as the reader's or player's offer without leaving it. Now Playing
     * opened or closed over the reader keeps the schedule as it is.
     */
    private fun bookOpenChanged() {
        val open = bookOpen && foreground
        if (open == (openBookSyncs != null)) return
        openBookSyncs?.cancel()
        openBookSyncs = null
        bookOpenedAt = if (open) nowSeconds() else null
        if (!open) return
        openBookSyncs = scope.launch {
            while (true) {
                val next = OpenBookSyncRules.nextSync(bookOpenedAt, foreground && bookOpen, nowSeconds()) ?: break
                delay(((next - nowSeconds()) * 1000).toLong().coerceAtLeast(0))
                if (OpenBookSyncRules.nextSync(bookOpenedAt, foreground && bookOpen, nowSeconds()) == null) break
                syncNow()
            }
        }
    }

    /** Starts listening to an audiobook File, and opens Now Playing. */
    fun listen(fileId: Long) {
        val session = session ?: return
        session.player.open(fileId, autoplay = true)
        showPlayer(true)
        noteOpened(session, fileId)
    }

    /**
     * Plays an audiobook File from seconds in, such as a chapter's start,
     * and opens Now Playing once it opened. One that couldn't, such as a
     * File a sync just removed, leaves the page showing.
     */
    fun listen(fileId: Long, from: Double) {
        val session = session ?: return
        scope.launch {
            if (!session.player.play(fileId, from) || this@AppModel.session !== session) return@launch
            showPlayer(true)
            noteOpened(session, fileId)
        }
    }

    /** Notes the File's Book as opened on this device, for Home's Recent Reference. */
    private fun noteOpened(session: AccountSession, fileId: Long) {
        scope.launch {
            try {
                session.store.noteOpened(fileId)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log(Diagnostics.Category.App, "file $fileId: couldn't note it opened: ${describe(error)}")
            }
        }
    }

    // Reading

    /** The fonts imported for the reader, kept for every account on this device. */
    val readerFonts = ImportedFontStore(context.filesDir.resolve("reader-fonts"), ::readsAsFont)

    /** The reader's pages, booted while a Book with an ebook shows (ADR 0026). */
    val readerPages = ReaderPagePool(context, readerFonts)

    private val readerShared = ReaderShared(context, settings, readerFonts, readerPages, { connection }, scope) { log(Diagnostics.Category.Reader, it) }

    /** The ebook, comic or PDF open in its reader, which records reading whatever the screen does, as the player records listening. */
    var reader: OpenReader? by mutableStateOf(null)
        private set

    /** Opens an ebook, comic or PDF File in its reader, closing Now Playing over it; page opens a comic or PDF there rather than at its place. */
    fun read(fileId: Long, page: Int? = null) {
        val session = session ?: return
        noteOpened(session, fileId)
        scope.launch {
            val file = try {
                session.store.read { readingFile(it, fileId) }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log(Diagnostics.Category.Reader, "file $fileId: couldn't read it from the catalog: ${describe(error)}")
                return@launch
            }
            if (file == null || session !== this@AppModel.session) return@launch
            closeReader()
            showPlayer(false)
            val requestSync = { scope.launch { syncNow() }; Unit }
            reader = if (file.isPageBased) {
                OpenReader.Pages(PageReaderModel(file, session, readerShared, page, requestSync, onGone = ::closeReader))
            } else {
                OpenReader.Reflowable(ReaderModel(file, session, readerShared, requestSync = requestSync, onGone = ::closeReader))
            }
            bookOpenChanged()
        }
    }

    /** Closes the reader, recording what was read. */
    fun closeReader() {
        val open = reader ?: return
        open.close()
        reader = null
        bookOpenChanged()
        // A Book finished while it was open here keeps its Downloads until
        // a sync after it closes.
        if (session?.downloads?.waitingForReader == true) scope.launch { syncNow() }
    }

    /** Clears the notes about changes the server refused, once read. */
    fun dismissJournalNotes() {
        val session = session ?: return
        scope.launch {
            try {
                session.store.dismissJournalNotes()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log(Diagnostics.Category.Sync, "couldn't clear the notes: ${describe(error)}")
            }
        }
    }

    /** Whether a File can be opened now: online, downloaded, or already playing. */
    fun canOpen(fileId: Long): Boolean {
        val session = session ?: return false
        return ConnectionRules.canOpen(
            connection, downloaded = connection != Connection.Online && session.downloads.localFile(fileId) != null,
            playing = session.player.file?.fileId == fileId && session.player.isPlaying,
        )
    }

    /** Opens a page from Now Playing, which closes to show it, pushed unless it's the page under the player. */
    fun showFromPlayer(route: Route) {
        showPlayer(false)
        navigation = navigation.show(route)
    }

    /**
     * Keeps the media session's service bound while the app runs, so the
     * notification and headphones reach the player from the first play.
     */
    private val mediaController = MediaController.Builder(context, SessionToken(context, ComponentName(context, PlaybackService::class.java))).buildAsync()

    /**
     * A change was made to send, as the player's: a sync sends it now, or
     * once there's a network.
     */
    private fun requestSync() {
        val session = session ?: return
        if (!network.available) return SyncWorker.schedule(context)
        scope.launch {
            syncNow()
            // A server that didn't answer is tried again in the background,
            // so a pause or a session's end reaches it without the app open.
            if (session.store.read(::sendableCount) > 0) SyncWorker.schedule(context)
        }
    }

    /**
     * The background sync's turn (SyncWorker): sends what the journal holds.
     * Returns false to try again later.
     */
    suspend fun syncInBackground(): Boolean {
        val session = session ?: return true
        if (session.store.read(::sendableCount) == 0) return true
        syncNow()
        return session.store.read(::sendableCount) == 0
    }

    private fun downloadNetwork(network: DeviceNetwork) = when {
        !network.available -> DownloadNetwork.Offline
        // Wi-Fi or Ethernet that isn't metered: an unmetered cellular plan
        // isn't Wi-Fi, though WorkManager's constraint lets it by.
        network.unmetered -> DownloadNetwork.Wifi
        else -> DownloadNetwork.Metered
    }

    // The account showing

    private var showing: AccountSession? by mutableStateOf(null)
    private val currentSession = MutableStateFlow<AccountSession?>(null)

    var session: AccountSession?
        get() = showing
        private set(value) {
            showing = value
            currentSession.value = value
        }

    /**
     * The account showing, for what follows it outside the screens, such as
     * Android Auto's lists: Compose state changes aren't sent until a screen
     * has shown, and a car can start the app without one.
     */
    val sessions: StateFlow<AccountSession?> = currentSession.asStateFlow()

    var syncStatus: SyncStatus by mutableStateOf(SyncStatus.Idle)
        private set

    /**
     * Set when the server ended this installation's sign-in, for the sign-in
     * screen to explain.
     */
    var signedOutAccount: Account? by mutableStateOf(null)
        private set

    /**
     * The account signed out because the server at its address is no longer
     * the one it was made on, which the sign-in screen explains instead.
     */
    var serverReplacedAccountId: String? by mutableStateOf(null)
        private set

    /**
     * An account the server signed out while another took over, which the
     * tabs' notices say until dismissed or it signs in again.
     */
    var endedSignIn: Account? by mutableStateOf(null)
        private set

    // Navigation

    /** The tab showing, and each tab's pages. */
    var navigation by mutableStateOf(TabNavigation())
        private set

    var showingAccount by mutableStateOf(false)

    /** The sign-in screen for adding another account is open. */
    var addingAccount by mutableStateOf(false)
        private set

    /** Asks a tab's first screen to scroll to its top; each ask is a new number. */
    val scrollToTop = mutableStateMapOf<AppTab, Int>()

    // The Library

    /** The Library picked, kept for each account, or 0 for every Library. */
    var libraryId by mutableLongStateOf(0)
        private set

    /** What the Library grid is narrowed to. */
    var filter by mutableStateOf(LibraryFilter())

    /**
     * The order picked on this device for the Library showing, in the sort
     * parameter form, or null for the one the user saved on the web.
     */
    var sortSpec: String? by mutableStateOf(null)
        private set

    // Connection

    /** Whether the account's server can be reached, which every screen shows. */
    var connection by mutableStateOf(Connection.Online)
        private set

    private var network = DeviceNetwork(available = true, unmetered = false)
    private var foreground = false
    private var checking: Job? = null

    /** The Server Addresses of the account showing, in order of preference. */
    var addresses: List<String> by mutableStateOf(emptyList())
        private set

    /** The address the account showing uses now, or null with none answering as its server. */
    var addressInUse: String? by mutableStateOf(null)
        private set

    /** The address the Account sheet shows in use, which stays through the check after a network change. */
    var addressShown: String? by mutableStateOf(null)
        private set

    private var shownAddressRule = ShownAddress()

    private fun showAddress(update: ShownAddress.() -> Unit) {
        shownAddressRule.update()
        addressShown = shownAddressRule.address
    }

    /**
     * Checks again every so often while a less preferred address is in use,
     * so a brief outage at home doesn't leave the app on the slower address
     * until the network next changes.
     */
    private var preferring: Job? = null

    /**
     * Android Auto is showing the app, which, like the app being in front,
     * keeps checking a server that can't be reached.
     */
    private var carShowing = false

    private val syncs = SyncRunner(scope) { syncRunning = it }
    private var syncRunning by mutableStateOf(false)
    private var feedProgress: FeedProgress? by mutableStateOf(null)

    val isSyncing: Boolean get() = syncRunning || isSigningOut

    /** The accounts being signed out while their unsent changes go, during which they start no sync. */
    private var signingOut by mutableStateOf(emptySet<String>())

    /** The account showing is being signed out, sending its unsent changes. */
    val isSigningOut: Boolean get() = session?.account?.id?.let { it in signingOut } == true

    /**
     * How far a download longer than a page of the feed has got, while its
     * sync runs.
     */
    val downloadProgress: FeedProgress? get() = if (syncRunning) feedProgress else null

    /** Shows opened's tabs, on tab: the one showing, so switching accounts keeps it. */
    private fun show(opened: AccountSession?, tab: AppTab = navigation.tab) {
        val old = session
        // What it holds is recorded before its account closes.
        closeReader()
        session = opened
        showPlayer(false)
        // Its screens are gone and its sync stopped, so nothing reads it. Its
        // player lets go of ExoPlayer first, keeping what was listened.
        old?.let { scope.launch { it.close() } }
        opened?.downloads?.networkChanged(downloadNetwork(network))
        opened?.start()
        sessionChanged(tab)
        // It was about the sign-in screen this takes the place of.
        clearSignInOutcome()
    }

    private fun sessionChanged(tab: AppTab) {
        val session = session
        navigation = TabNavigation(tab)
        showingAccount = false
        stopPrefetching()
        stopChecking()
        stopPreferring()
        feedProgress = null
        libraryId = session?.let { settings.long(accounts.data(it.account.id).libraryKey) } ?: 0
        filter = LibraryFilter()
        sortSpec = session?.let { settings.string(accounts.data(it.account.id).sortKey(libraryId)) }
        // An offer from a sign-in screen that's gone with the account it was over.
        addressOffer = null
        if (session == null) {
            connection = if (network.available) Connection.Online else Connection.Offline
            addresses = emptyList()
            addressInUse = null
            shownAddressRule = ShownAddress()
            addressShown = null
            return
        }
        // The account's server: reachable until a request or a check says
        // not, on whatever network the device has.
        session.client.reachability.networkChanged(network.available)
        session.client.reachability.observe {
            scope.launch {
                // As it is by then: requests on several threads can tell of
                // their changes out of order.
                val now = session.client.reachability.connection
                if (this@AppModel.session === session && now != connection) connectionChanged(now)
            }
        }
        connection = session.client.reachability.connection
        addresses = accounts[session.account.id]?.addresses ?: session.account.addresses
        addressInUse = session.client.addressInUse
        shownAddressRule = ShownAddress()
        showAddress { inUse(addressInUse) }
        session.client.observeAddress {
            scope.launch { if (this@AppModel.session === session) addressChanged(session.client.addressInUse) }
        }
        // Finds the address to use now, so the first requests don't wait for it.
        checkServer()
    }

    // Navigation

    /** Puts back where the user was, for the account they were in. */
    fun restoreNavigation(accountId: String?, saved: TabNavigation) {
        if (accountId != null && accountId == session?.account?.id && navigation == TabNavigation()) navigation = saved
    }

    fun push(route: Route) {
        navigation = navigation.push(route)
    }

    /** Back from the page showing, or from another tab's first screen, to Home. */
    fun back() {
        navigation = if (navigation.path(navigation.tab).isEmpty()) navigation.select(AppTab.Home) else navigation.pop()
    }

    /** Away from the page of a List just deleted. */
    fun leaveDeletedList() {
        navigation = navigation.leaveDeletedList()
    }

    /** Opens a Book from one of its own pages, such as a File's. */
    fun returnTo(route: Route) {
        navigation = navigation.returnTo(route)
    }

    /**
     * Shows tab, or with it showing already, goes back to its first screen,
     * or on that, back to its top.
     */
    fun choose(tab: AppTab) {
        when {
            navigation.tab != tab -> navigation = navigation.select(tab)
            navigation.path(tab).isNotEmpty() -> navigation = navigation.popToRoot(tab)
            else -> scrollToTop[tab] = (scrollToTop[tab] ?: 0) + 1
        }
    }

    // The Library

    fun pickLibrary(id: Long) {
        val account = session?.account ?: return
        if (id == libraryId) return
        settings.set(accounts.data(account.id).libraryKey, id.toString())
        showLibrary(id)
    }

    private fun showLibrary(id: Long) {
        if (id == libraryId) return
        libraryId = id
        sortSpec = session?.let { settings.string(accounts.data(it.account.id).sortKey(id)) }
        // Filters belong to the Library they were picked in, as the web drops
        // them with the Library's address.
        filter = LibraryFilter()
    }

    /** The order picked on this device for a Library of the account showing. */
    fun sortSpec(libraryId: Long): String? = session?.let { settings.string(accounts.data(it.account.id).sortKey(libraryId)) }

    fun pickSort(spec: String?) {
        val account = session?.account ?: return
        settings.set(accounts.data(account.id).sortKey(libraryId), spec)
        sortSpec = spec
    }

    // Connection

    private fun connectionChanged(now: Connection) {
        val before = connection
        connection = now
        session?.player?.connectionChanged(now)
        reader?.connectionChanged(now)
        when (now) {
            Connection.Online -> {
                stopChecking()
                // Back: what waited goes now.
                if (before != Connection.Online) scope.launch { syncNow() }
            }
            Connection.Offline -> {
                stopChecking()
                // A sync in flight can't finish; it would only time out.
                syncs.stop()
                syncStatus = SyncStatus.Offline
            }
            Connection.Unreachable -> {
                syncs.stop()
                syncStatus = SyncStatus.Offline
                startChecking()
            }
        }
    }

    private fun networkChanged(now: DeviceNetwork) {
        val before = network
        network = now
        val change = if (now != before) shownAddressRule.networkChanged(now.available) else null
        addressShown = shownAddressRule.address
        // A home address that answered on the last network may be someone
        // else's server on this one, and with no network none answers. This
        // goes first, so a Download woken below doesn't start there.
        if (now != before) session?.client?.networkChanged(now.available)
        session?.downloads?.networkChanged(downloadNetwork(now))
        if (!now.unmetered) {
            stopPrefetching()
        } else if (!before.unmetered) {
            session?.let(::prefetchCoversIfWanted)
        }
        if (now.available != before.available) {
            session?.client?.reachability?.networkChanged(now.available)
            if (session == null) connection = if (now.available) Connection.Online else Connection.Offline
        }
        // After the connection says there's a network, so a stream stopped
        // here plays on once an address answers, rather than saying it needs
        // a connection.
        if (now != before && now.available) session?.player?.networkChanged()
        // A quick check says at once whether this network reaches the server,
        // rather than the first request finding out the slow way, and which
        // of its addresses to use on it.
        if (now.available && change != null) settleAddress(change)
    }

    /** Checks which address answers after a network change, and then shows what it found. */
    private fun settleAddress(change: Int) {
        val session = session ?: return
        scope.launch {
            session.client.checkServer()
            if (this@AppModel.session === session) showAddress { checked(change, session.client.addressInUse) }
        }
    }

    /** Asks the server whether it can be reached, quickly. */
    private fun checkServer() {
        val session = session ?: return
        scope.launch { session.client.checkServer() }
    }

    /**
     * Asks the server now, and keeps asking while it can't be reached, as
     * when the app comes to the front, or a car is asked to stream with the
     * server out of reach.
     */
    fun checkConnection() {
        if (connection == Connection.Online) {
            // A more preferred address may answer now, as at home again.
            if (addresses.size > 1) checkServer()
            return
        }
        checkServer()
        if (connection == Connection.Unreachable) startChecking()
    }

    /**
     * While the server can't be reached and the app is in front or Android
     * Auto shows it, asks it again every so often, so the app notices it's
     * back without anyone waiting on a request.
     */
    private fun startChecking() {
        val session = session
        if (checking != null || !(foreground || carShowing) || session == null) return
        checking = scope.launch {
            while (isActive && !session.client.checkServer()) delay(20.seconds)
            checking = null
        }
    }

    private fun stopChecking() {
        checking?.cancel()
        checking = null
    }

    private fun addressChanged(now: String?) {
        val moved = now != null && now != addressInUse
        if (moved) log(Diagnostics.Category.App, "using address ${addresses.indexOf(now) + 1} of ${addresses.size}")
        addressInUse = now
        showAddress { inUse(now) }
        // A sync that failed at the address before goes again at this one.
        if (now != null && syncStatus == SyncStatus.Offline) scope.launch { syncNow() }
        if (moved && now != null) {
            // What waited for an address goes on at this one now, rather than
            // after the download worker's retry wait.
            session?.downloads?.addressChanged()
            session?.player?.addressChanged(now)
        }
        // With none, the checks while the server can't be reached take over.
        if (now != null && now != addresses.firstOrNull()) startPreferring() else stopPreferring()
    }

    private fun startPreferring() {
        val session = session
        if (preferring != null || session == null) return
        preferring = scope.launch {
            while (isActive && this@AppModel.session === session) {
                delay(PREFER_FIRST_EVERY)
                session.client.checkServer()
            }
        }
    }

    private fun stopPreferring() {
        preferring?.cancel()
        preferring = null
    }

    // Server Addresses

    /**
     * Adds a Server Address to the account showing, after asking who's
     * there: the account's server's is saved, another server's is refused,
     * and one that doesn't answer now is saved to use whenever it does. Null
     * when the account stopped showing meanwhile.
     */
    suspend fun addAddress(text: String): AddressAdded? {
        val session = session ?: return null
        val address = try {
            ServerAddress.parse(text).url
        } catch (error: ServerAddress.ProblemException) {
            return AddressAdded.Invalid(error.problem)
        }
        val account = accounts[session.account.id] ?: return null
        if (address in account.addresses) return AddressAdded.Duplicate
        val answered = session.client.probe(address) as? ApiClient.Probe.Answered
        val verdict = ServerAddresses.adding(ServerAddresses.answer(answered?.instanceId, account.instanceId))
        if (verdict == ServerAddresses.Adding.Refused) return AddressAdded.Refused
        // Not once the asker has moved on, as by editing what it asked about.
        currentCoroutineContext().ensureActive()
        if (this.session !== session) return null
        if (address in addresses) return AddressAdded.Duplicate
        if (!changeAddresses(session.account.id) { it + address }) return null
        log(Diagnostics.Category.App, "added address ${addresses.size}, which ${if (verdict == ServerAddresses.Adding.Saved) "answered" else "didn't answer"}")
        return if (verdict == ServerAddresses.Adding.Saved) AddressAdded.Saved else AddressAdded.SavedUnreachable
    }

    /** Moves the account showing's address at index by offset places, -1 up and 1 down, changing which it prefers. */
    fun moveAddress(index: Int, offset: Int) {
        val session = session ?: return
        changeAddresses(session.account.id) { ServerAddresses.moved(it, index, offset) }
    }

    /** Removes the account showing's address at index, unless it's the last. */
    fun removeAddress(index: Int) {
        val session = session ?: return
        changeAddresses(session.account.id) { list -> if (list.size > 1) list.filterIndexed { at, _ -> at != index } else list }
    }

    /**
     * Saves an account's addresses changed, and, for the account showing,
     * uses them at once, checking which answers. Whether they were saved.
     */
    private fun changeAddresses(accountId: String, change: (List<String>) -> List<String>): Boolean {
        val stored = accounts[accountId] ?: return false
        val next = change(stored.addresses)
        if (next.isEmpty()) return false
        if (next == stored.addresses) return true
        if (!accounts.save(stored.withAddresses(next), makeCurrent = false)) {
            log(Diagnostics.Category.App, "couldn't save an account's addresses")
            return false
        }
        accountsChanged++
        val session = session
        if (session?.account?.id == accountId) {
            addresses = next
            session.client.setAddresses(next)
            // Moved, the address in use may be the first now, or no longer.
            addressChanged(session.client.addressInUse)
            checkServer()
        }
        return true
    }

    /**
     * The account the sign-in screen's address could be added to instead of
     * signing in, which the screen asks about.
     */
    var addressOffer: AddressOffer? by mutableStateOf(null)
        private set

    /**
     * The account on this device for username on the server at the typed
     * address, which hasn't that address yet, found by asking who's there.
     * It's asked only when an account has that username, so a first sign-in
     * waits for nothing more.
     */
    private suspend fun addressOfferFor(server: String, username: String): AddressOffer? {
        val address = try {
            ServerAddress.parse(server).url
        } catch (_: ServerAddress.ProblemException) {
            return null
        }
        if (AccountStore.offerable(accounts.accounts, address, username, credentials::contains).isEmpty()) return null
        val answered = ApiClient(address, credential = null, installation = installation).probe(address) as? ApiClient.Probe.Answered ?: return null
        val account = AccountStore.addressOffer(accounts.accounts, address, answered.instanceId, username, credentials::contains) ?: return null
        return AddressOffer(account, address)
    }

    /**
     * Adds the offered address to its account rather than signing in, so no
     * other Device is made on the server, and shows that account.
     */
    fun acceptAddressOffer() {
        val offer = addressOffer ?: return
        addressOffer = null
        if (!changeAddresses(offer.account.id) { if (offer.address in it) it else it + offer.address }) return
        log(Diagnostics.Category.App, "added an address to an account from the sign-in screen")
        if (addingAccount) closeAddAccount()
        if (session?.account?.id != offer.account.id) switchAccount(offer.account.id)
    }

    fun dismissAddressOffer() {
        addressOffer = null
    }

    // Android Auto

    /**
     * Android Auto started showing the app, perhaps with the phone's screen
     * never on: the server is checked as it is with the app in front, and
     * synced, so another device's place is here before listening in the car.
     */
    fun carConnected() {
        if (carShowing) return
        carShowing = true
        log(Diagnostics.Category.Player, "Android Auto connected")
        checkConnection()
        scope.launch { syncNow() }
    }

    /**
     * Android Auto went, as when the car turns off, with the app perhaps
     * never on screen: what was listened goes now, and the background sync
     * sends it later if the server can't be reached from the car.
     */
    fun carDisconnected() {
        if (!carShowing) return
        carShowing = false
        log(Diagnostics.Category.Player, "Android Auto disconnected")
        if (!foreground) stopChecking()
        val session = session ?: return
        scope.launch {
            syncNow()
            if (this@AppModel.session === session && session.store.read(::sendableCount) > 0) SyncWorker.schedule(context)
        }
    }

    // Accounts

    /**
     * Counts changes to the accounts that change neither the account showing
     * nor the sign-in screen's, such as removing one from the Account sheet or
     * changing which is primary.
     */
    private var accountsChanged by mutableIntStateOf(0)

    /** Every account this installation signed in to, the current one first. */
    val allAccounts: List<Account>
        get() {
            // The account store isn't observable; what shows changes whenever
            // the list does.
            session
            signedOutAccount
            accountsChanged
            val current = accounts.current?.id
            return accounts.accounts.sortedBy { it.id != current }
        }

    /**
     * The account showing as saved now, such as with addresses added since
     * its session opened with its copy.
     */
    val currentAccount: Account?
        get() {
            accountsChanged
            val showing = session ?: return null
            return accounts[showing.account.id] ?: showing.account
        }

    /** The accounts the sign-in screen offers instead: signed in, to open, then signed out, to sign in to again or remove. */
    val signInScreenAccounts: List<Account>
        get() = AccountSwitching.onSignInScreen(allAccounts, except = signedOutAccount?.id, hasCredential = credentials::contains)

    /** Whether account is signed out on this device, and so can be removed from it. */
    fun isSignedOut(account: Account): Boolean = AccountSwitching.isSignedOut(account, credentials::contains)

    /**
     * Removes a signed-out account from this device, with everything kept for
     * it, unsent changes included. It takes its turn with sign-ins and
     * sign-outs, one of which may have signed it in again meanwhile. Removed
     * while its sign-in screen showed, the plain one shows.
     */
    fun removeAccount(id: String) {
        scope.launch {
            changingAccounts.withLock {
                if (id == session?.account?.id || !accounts.remove(id)) {
                    log(Diagnostics.Category.App, "didn't remove an account: it's signed in, gone, or the list couldn't be saved")
                    return@withLock
                }
                // Its session closed when it signed out, which stopped its
                // transfers; any WorkManager kept from before then go too.
                WorkManager.getInstance(context).cancelUniqueWork(DownloadManager.workName(id))
                looks.remove(id)
                if (signedOutAccount?.id == id) {
                    signedOutAccount = null
                    clearSignInOutcome()
                }
                if (serverReplacedAccountId == id) serverReplacedAccountId = null
                if (endedSignIn?.id == id) endedSignIn = null
                accountsChanged++
                log(Diagnostics.Category.App, "removed a signed-out account")
            }
        }
    }

    /** The account the app opens each time it starts, or null for the one it was on when it ended. */
    val primaryAccountId: String?
        get() {
            // A sign-in that replaces the primary account passes it on.
            session
            accountsChanged
            return accounts.primary?.id
        }

    /** What pressing and holding account in a list of accountCount offers for being primary. */
    fun primaryAction(account: Account, primaryId: String?, accountCount: Int): PrimaryAction? =
        AccountSwitching.primaryAction(account, primaryId, accountCount, credentials::contains)

    /** Makes an account the one the app opens each time it starts, or with null, leaves none. */
    fun setPrimaryAccount(id: String?) {
        if (!accounts.setPrimary(id)) {
            log(Diagnostics.Category.App, "couldn't change the primary account")
            return
        }
        accountsChanged++
    }

    /**
     * Opens the primary account when the app opens from the launcher with its
     * process still running, as after it's swiped away from the recent apps,
     * as a new process does: on its Home, with nothing left open, even when
     * it's the account showing already.
     */
    fun openPrimary() {
        val primary = accounts.primary ?: return
        val playing = session?.player?.isPlaying == true
        if (!AccountSwitching.opensPrimary(primary, playing, carShowing) { credentials[it] != null }) return
        // A sign-in started before, from Add Server or a signed-out
        // account's screen, mustn't take over once it's answered.
        launcherOpens++
        if (addingAccount) {
            closeAddAccount()
        } else {
            signInAttempts++
            signingIn = false
            clearSignInOutcome()
        }
        if (primary.id == session?.account?.id) {
            closeReader()
            showPlayer(false)
            showingAccount = false
            navigation = TabNavigation(AppTab.Home)
        } else {
            switchAccount(primary.id, AppTab.Home)
        }
    }

    /** Counts openPrimary's resets, which cancel sign-ins started before them. */
    private var launcherOpens = 0

    /**
     * Opens another account at once: each has its own database, so what shows
     * is that account's copy, and a sync brings it up to date. One whose
     * sign-in ended opens the sign-in screen for it.
     */
    fun switchAccount(id: String, tab: AppTab = navigation.tab) {
        val account = accounts[id] ?: return
        if (id == session?.account?.id) return
        syncs.stop()
        syncStatus = SyncStatus.Idle
        accounts.save(account)
        val opened = if (account.signedOut) null else credentials[id]?.let { openSessionOrNull(account, it) }
        signedOutAccount = if (opened == null) account else null
        // What went wrong signing in to another account isn't this one's.
        clearSignInOutcome()
        show(opened, tab)
        if (opened != null) scope.launch { syncNow() }
    }

    fun addAccount() {
        showingAccount = false
        signInProblem = null
        addingAccount = true
    }

    /** Closes Add Server, canceling a sign-in started there. */
    fun closeAddAccount() {
        addingAccount = false
        addressOffer = null
        addServerClosings++
        signInAttempts++
        signingIn = false
        clearSignInOutcome()
    }

    private var addServerClosings = 0

    fun dismissEndedSignIn() {
        endedSignIn = null
    }

    /** Each account's color and icon on this device. */
    private val looks = mutableStateMapOf<String, AccountLook>()

    fun look(accountId: String): AccountLook = looks[accountId] ?: settings.string(accounts.data(accountId).lookKey)
        ?.let { saved -> runCatching { json.decodeFromString(AccountLook.serializer(), saved) }.getOrNull() } ?: AccountLook()

    fun setLook(accountId: String, look: AccountLook) {
        looks[accountId] = look
        settings.set(accounts.data(accountId).lookKey, json.encodeToString(AccountLook.serializer(), look))
    }

    // Signing in and out

    /** The sign-in screen's sign-in is running. */
    var signingIn by mutableStateOf(false)
        private set

    /** Why the sign-in screen's last sign-in didn't open its account. */
    var signInProblem: SignInProblem? by mutableStateOf(null)
        private set

    /**
     * The sign-in the screen asks for a new password to finish, because its
     * password is a temporary one (PasswordReset): as it was sent, so the new
     * password goes with it to the same server and username even if the
     * fields changed while it was underway. It's here, in memory only, so
     * the new password page goes on working when the screen is made again,
     * as when the phone turns: the screen keeps its password out of saved
     * state, which Android keeps on disk.
     */
    private var pendingReset: PendingReset? by mutableStateOf(null)

    private class PendingReset(val server: String, val username: String, val password: String)

    /** The sign-in screen's password is a temporary one, so it asks for a new one. */
    val choosingNewPassword: Boolean get() = pendingReset != null

    /** Whose temporary password the sign-in screen asks for a new one for. */
    val newPasswordUsername: String? get() = pendingReset?.username

    /**
     * Replaces the temporary password the last sign-in found with
     * newPassword, and signs in with it.
     */
    fun replaceTemporaryPassword(newPassword: String, confirmation: String) {
        val reset = pendingReset ?: return
        startSignIn(reset.server, reset.username, reset.password, newPassword, confirmation, offersAddress = false)
    }

    /** Leaves the new password for the sign-in form, to sign in some other way. */
    fun leaveNewPassword() {
        signInAttempts++
        signingIn = false
        clearSignInOutcome()
    }

    /** Forgets what the sign-in screen's last sign-in left: its problem, and a temporary password it found. */
    private fun clearSignInOutcome() {
        signInProblem = null
        pendingReset = null
    }

    /** Tells the screen's last sign-in from one it turned away from. */
    private var signInAttempts = 0

    /**
     * How many sign-ins have opened their account, for the screen to tell
     * the one it submitted went in, so autofill can offer to save it.
     */
    var signIns by mutableIntStateOf(0)
        private set

    /**
     * Signs in, and downloads the catalog. It's the model's, so it ends in an
     * account or a problem even when the screen it was started on goes away
     * partway, as when the phone turns.
     */
    fun signIn(server: String, username: String, password: String, offersAddress: Boolean = true) {
        startSignIn(server, username, password, newPassword = null, confirmation = null, offersAddress = offersAddress)
    }

    private fun startSignIn(server: String, username: String, password: String, newPassword: String?, confirmation: String?, offersAddress: Boolean) {
        if (newPassword != null) {
            PasswordReset.problem(newPassword, confirmation.orEmpty())?.let {
                signInProblem = SignInProblem.NewPassword(it)
                return
            }
        }
        val attempt = ++signInAttempts
        signingIn = true
        signInProblem = null
        addressOffer = null
        scope.launch {
            // An address of an account already here is offered to it first,
            // before the temporary password was found out.
            if (offersAddress) {
                val offer = addressOfferFor(server, username)
                if (attempt != signInAttempts) return@launch
                if (offer != null) {
                    signingIn = false
                    addressOffer = offer
                    return@launch
                }
            }
            val problem = openAccount(server, username, password, newPassword)
            if (attempt != signInAttempts) return@launch
            signingIn = false
            if (problem is SignInProblem.NeedsNewPassword) {
                pendingReset = PendingReset(server, username, password)
            } else {
                signInProblem = problem
            }
        }
    }

    /** Opens the account and starts its sync, or returns why it can't. */
    private suspend fun openAccount(server: String, username: String, password: String, newPassword: String? = null): SignInProblem? {
        try {
            signInTo(server, username, password, newPassword)
        } catch (problem: SignInProblem) {
            return problem
        }
        scope.launch { syncNow() }
        return null
    }

    private suspend fun signInTo(server: String, username: String, password: String, newPassword: String?) {
        val address = try {
            ServerAddress.parse(server)
        } catch (error: ServerAddress.ProblemException) {
            throw SignInProblem.Address(error.problem)
        }
        val client = ApiClient(address.url, credential = null, installation = installation)
        val startedAt = accountsOpened
        val closingsAtStart = addServerClosings.takeIf { addingAccount }
        val launcherOpensAtStart = launcherOpens
        val response = try {
            // Signs in with the newest protocol both sides accept, from the
            // server info (ADR 0037). One that can't be read signs in with
            // protocol 1, as released apps do, and the sign-in itself says
            // what's wrong.
            try {
                val info = client.serverInfo()
                client.speak(AppProtocol.choose(info.protocolMin, info.protocolMax))
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
            }
            client.signIn(username, password, newPassword)
        } catch (error: ApiError) {
            if (error is ApiError.PasswordResetRequired && newPassword == null && offersPasswordReset(client)) {
                throw SignInProblem.NeedsNewPassword()
            }
            throw SignInProblem.Refused(error)
        }
        changingAccounts.withLock { open(response, address, startedAt, closingsAtStart, launcherOpensAtStart) }
    }

    /**
     * The server takes a new password at sign-in (PasswordReset). One from
     * before has the user change it on the web. The server lists the
     * capabilities of the protocol it's asked in, so it's asked in the
     * newest both accept, which the sign-in spoke unless it couldn't read
     * the server info and fell back to protocol 1. A server that can't be
     * asked says why, rather than being taken for one from before.
     */
    private suspend fun offersPasswordReset(client: ApiClient): Boolean = try {
        val info = client.serverInfo()
        client.speak(AppProtocol.choose(info.protocolMin, info.protocolMax))
        PasswordReset.CAPABILITY in client.serverInfo().capabilities
    } catch (error: ApiError) {
        throw SignInProblem.Refused(error)
    }

    /**
     * Ends a sign-in that won't open its account by signing its credential
     * out. A Device that sign-in made recorded nothing, so the server
     * deletes it; one it took back is signed out again.
     */
    private fun abandon(response: SignInResponse, address: ServerAddress, problem: SignInProblem): SignInProblem {
        val device = ApiClient(address.url, response.credential, installation)
        scope.launch { device.signOut() }
        return problem
    }

    /**
     * Whether a sign-in or sign-out is changing the accounts. Each waits on
     * the server or the disk partway, and one that ran in between could undo
     * the other's work, so they take turns.
     */
    private val changingAccounts = Mutex()

    /**
     * How many accounts sign-ins have opened, and when each last was, so a
     * sign-in answered late can tell what opened while it waited.
     */
    private var accountsOpened = 0
    private val openedAt = mutableMapOf<String, Int>()

    /**
     * Opens the account a sign-in is for, replacing the one for a server that
     * was here before, and shows it. Each sign-in matches accounts only once
     * those before it have finished, so two can't both replace the same
     * account.
     */
    private suspend fun open(response: SignInResponse, address: ServerAddress, startedAt: Int, closingsAtStart: Int?, launcherOpensAtStart: Int) {
        // A sign-in from Add Server, canceled since, mustn't replace an
        // account once the user has turned away from it, nor one the app
        // has since opened again from the launcher.
        fun canceled() = (closingsAtStart != null && closingsAtStart != addServerClosings) || launcherOpensAtStart != launcherOpens
        if (canceled()) throw abandon(response, address, SignInProblem.Canceled())
        val match = accounts.match(address.url, response.user.id, response.server.instanceId)
        val known = (match as? AccountMatch.Same)?.account
        val replaced = (match as? AccountMatch.Replaced)?.account
        // An account a sign-in opened while this one waited for its answer is
        // newer than that answer, which may be from a server since replaced
        // again, so it isn't removed on that answer's word.
        if (replaced != null && (openedAt[replaced.id] ?: 0) > startedAt) {
            throw abandon(response, address, SignInProblem.Overtaken())
        }
        val made = Account(
            id = known?.id ?: UUID.randomUUID().toString(), server = address.url, username = response.user.username,
            userId = response.user.id, deviceId = response.deviceId, serverVersion = response.serverVersion,
            thumbnailRenderKey = response.server.thumbnailRenderKey,
            capabilities = AppProtocol.capabilities(
                response.server.capabilities, AppProtocol.choose(response.server.protocolMin, response.server.protocolMax),
            ),
            signedOut = false, instanceId = response.server.instanceId,
            protocolMin = response.server.protocolMin, protocolMax = response.server.protocolMax,
        )
        // Signed in again at one of its addresses, it keeps them all.
        val account = known?.let { made.withAddresses(it.addresses) } ?: made
        // A new account that couldn't open leaves nothing behind. A known one,
        // and one it would replace, stay signed in or out as they were; at
        // most a known one's copy downloads again.
        fun giveUp(problem: SignInProblem): SignInProblem {
            if (known == null) accounts.data(account.id).remove(credentials, settings)
            return abandon(response, address, problem)
        }
        val opened = try {
            // An account already showing has its database open: one writer
            // and its readers, which the session made here takes the place of.
            openSession(account, response.credential)
        } catch (error: Exception) {
            throw giveUp(SignInProblem.Storage(error))
        }
        fun closeAndGiveUp(problem: SignInProblem): SignInProblem {
            scope.launch { opened.close() }
            return giveUp(problem)
        }
        // A copy kept from an earlier sign-in may be from a server since
        // reinstalled or restored at the same address, whose log has reused
        // its cursor. It downloads again from the start, and stays on screen
        // until that finishes.
        if (known != null) {
            try {
                opened.store.startOverIfNeeded(serverSaidSo = true)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                throw closeAndGiveUp(SignInProblem.Storage(error))
            }
            // Add Server may have closed meanwhile.
            if (canceled()) throw closeAndGiveUp(SignInProblem.Canceled())
        }
        // The replaced account's data goes once this one is saved, and its
        // unsent changes with it; the user is told how many. If it's still
        // open, nothing of it is stopped yet, since this sign-in can still
        // fail and leave it showing.
        val removedChanges = replaced?.let { unsentChanges(it) } ?: 0
        if (canceled()) throw closeAndGiveUp(SignInProblem.Canceled())
        // From here on nothing waits, so the credential, the account, and
        // what shows change together.
        val before = credentials[account.id]
        try {
            credentials[account.id] = response.credential
            if (!accounts.save(account, replacing = replaced)) {
                if (before == null) credentials.remove(account.id) else credentials[account.id] = before
                throw closeAndGiveUp(SignInProblem.NotSaved())
            }
        } catch (error: CredentialNotKept) {
            // The Device exists on the server, but this installation couldn't
            // keep its credential, so it signs that Device out again.
            log(Diagnostics.Category.App, "couldn't keep a credential: ${describe(error)}")
            throw closeAndGiveUp(SignInProblem.NotSaved())
        }
        openedAt[account.id] = ++accountsOpened
        // The sign-in just said which protocols the server accepts.
        protocolCheckedAt[account.id] = nowSeconds()
        // Before the sign-in screen goes, which reads it as it does.
        signIns++
        // A sync of the account showing until now must not land on this one,
        // nor sign it out.
        syncs.stop()
        syncStatus = SyncStatus.Idle
        signedOutAccount = null
        serverReplacedAccountId = null
        // Signed in again, or in its place on a server set up again.
        if (endedSignIn?.id == account.id || (replaced != null && endedSignIn?.id == replaced.id)) endedSignIn = null
        addingAccount = false
        // Signing in always lands on Home.
        show(opened, AppTab.Home)
        // Changes that couldn't be counted are said too. Without a
        // replacement, a notice from an earlier sign-in stays until it's
        // dismissed, shown only on its own account.
        if (replaced != null && removedChanges != 0) replacedAccountNotice = ReplacedAccountNotice(account.id, removedChanges)
        if (replaced != null) {
            log(Diagnostics.Category.App, "removed an account whose server was set up again, with ${removedChanges ?: "an unknown number of"} unsent changes")
        }
    }

    /**
     * How many changes account hasn't sent, or null when they couldn't be
     * counted: what's lost when it's replaced or removed.
     */
    suspend fun unsentChanges(account: Account): Int? = try {
        val open = session?.takeIf { it.account.id == account.id }
        open?.store?.read(::pendingCount) ?: com.shishobooks.shisho.core.unsentChanges(accounts.data(account.id).catalog)
    } catch (error: CancellationException) {
        throw error
    } catch (error: Exception) {
        log(Diagnostics.Category.App, "couldn't count an account's unsent changes: ${describe(error)}")
        null
    }

    /**
     * Said after signing in to a server set up again from scratch, when the
     * account it replaced had changes it never sent.
     */
    var replacedAccountNotice: ReplacedAccountNotice? by mutableStateOf(null)
        private set

    fun dismissReplacedAccountNotice() {
        replacedAccountNotice = null
    }

    /** The account a debug build's launch names, when there's none yet. */
    fun harnessSignIn(harness: HarnessSignIn) {
        launchedByHarness = true
        if (session != null) return
        scope.launch {
            openAccount(harness.server, harness.username, harness.password)?.let { problem ->
                log(Diagnostics.Category.App, "the harness's sign-in failed: ${describe(problem)}")
            }
        }
    }

    /**
     * Signs this installation out of the current account: it first sends
     * what the account hasn't sent, waiting at most
     * [SignOutRules.sendLimit], then the app forgets the credential and the
     * server ends it. The account's copy of the catalog, and anything not
     * sent, stay for signing in again. It takes its turn with sign-ins.
     */
    fun signOut() {
        val requested = session ?: return
        val accountId = requested.account.id
        if (accountId in signingOut) return
        signingOut = signingOut + accountId
        scope.launch {
            try {
                changingAccounts.withLock {
                    // A sign-in that opened the same account again meanwhile
                    // isn't what was signed out of.
                    if (session !== requested) return@launch
                    // What the player and reader hold is recorded first, so
                    // it's sent too.
                    requested.player.stop()
                    closeReader()
                    // Unsent changes go first, so signing in again after the
                    // server was set up from scratch rarely has any to lose.
                    // Offline, or with a server that doesn't answer, the
                    // account keeps them.
                    sendBeforeSigningOut(requested)
                    signingOut = signingOut - accountId
                    // The account signs out even if another was opened meanwhile.
                    credentials.remove(accountId)
                    // The account stays in the list, with its data, marked signed out.
                    accounts[accountId]?.let { accounts.save(it.copy(signedOut = true), makeCurrent = false) }
                    if (session?.account?.id == accountId) {
                        syncs.stop()
                        accounts.leaveCurrent()
                        signedOutAccount = null
                        syncStatus = SyncStatus.Idle
                        // Another account still signed in takes over.
                        val next = AccountSwitching.next(accountId, accounts.accounts, accounts.primary?.id) { credentials[it] != null }
                        if (next != null) switchAccount(next.id) else show(null)
                    }
                }
            } finally {
                signingOut = signingOut - accountId
            }
            requested.client.signOut()
        }
    }

    /** Set when the harness launched this debug build, which waits longer to send before signing out. */
    private var launchedByHarness = false

    /** Sends session's journal once, giving up after [SignOutRules.sendLimit]. */
    private suspend fun sendBeforeSigningOut(session: AccountSession) {
        val limit = SignOutRules.sendLimit(launchedByHarness)
        val sent = SignOutRules.send(network.available, limit, pending = { session.store.read(::pendingCount) }) {
            // A sync in flight may be pulling a long feed; only the journal
            // matters now. Events sent twice are taken once, by their ids.
            if (this.session === session) syncs.stop()
            session.sync.sendJournalCheckingFirst()
        }
        when (sent) {
            is SignOutRules.Sent.NotCounted -> log(Diagnostics.Category.Sync, "couldn't count changes before signing out: ${describe(sent.error)}")
            is SignOutRules.Sent.Failed -> log(Diagnostics.Category.Sync, "changes not sent before signing out: ${describe(sent.error)}")
            SignOutRules.Sent.TimedOut -> log(Diagnostics.Category.Sync, "changes not sent before signing out: no answer within $limit")
            SignOutRules.Sent.All, SignOutRules.Sent.NotTried -> Unit
        }
    }

    /**
     * The server ended the sign-in of ended's account. Its data stays,
     * waiting for the same user to sign in again. Another account still
     * signed in takes over, as when the user signs out, with a notice saying
     * so; with none, the sign-in screen opens for it.
     */
    private fun handleSignedOut(ended: AccountSession, serverReplaced: Boolean = false) {
        if (ended !== session) return
        val account = accounts[ended.account.id]?.copy(signedOut = true) ?: return
        syncs.stop()
        credentials.remove(account.id)
        serverReplacedAccountId = account.id.takeIf { serverReplaced }
        syncStatus = SyncStatus.Idle
        val next = AccountSwitching.next(account.id, accounts.accounts, accounts.primary?.id) { credentials[it] != null }
        if (next != null) {
            accounts.save(account, makeCurrent = false)
            endedSignIn = account
            switchAccount(next.id)
            return
        }
        accounts.save(account)
        signedOutAccount = account
        show(null)
    }

    private fun openSessionOrNull(account: Account, credential: String): AccountSession? = try {
        openSession(account, credential)
    } catch (error: Exception) {
        log(Diagnostics.Category.App, "couldn't open an account: ${describe(error)}")
        null
    }

    /** The account's session, whose responses keep its capabilities current. */
    private fun openSession(account: Account, credential: String) = AccountSession(
        account, accounts.data(account.id), credential, shared,
        onCapabilities = { listed ->
            scope.launch {
                // A server that changed what it lists may accept other
                // protocols now, as after an upgrade or a rollback: the next
                // sync asks.
                if (accounts[account.id]?.let { it.capabilities != listed } == true) protocolCheckedAt.remove(account.id)
                updateAccount(account.id) { it.copy(capabilities = listed) }
            }
        },
        onInstance = { instance -> scope.launch { updateAccount(account.id) { it.copy(instanceId = instance) } } },
        // No address answers as the account's server, and another server
        // answers where it was: it was set up again.
        onServerReplaced = {
            scope.launch {
                val showing = session
                if (showing?.account?.id == account.id) handleSignedOut(showing, serverReplaced = true)
            }
        },
        onFeedProgress = { progress -> withContext(Dispatchers.Main) { if (session?.account?.id == account.id) feedProgress = progress } },
        requestSync = { scope.launch { if (session?.account?.id == account.id) requestSync() } },
        onNeedsSync = { recheckProtocol ->
            scope.launch {
                if (recheckProtocol) protocolCheckedAt.remove(account.id)
                if (session?.account?.id == account.id) syncNow()
            }
        },
        // Now Playing closes rather than showing nothing.
        onPlayerFileGone = { if (session?.account?.id == account.id) showPlayer(false) },
    )

    /**
     * Changes what's saved of an account. A session's account is as it was
     * when the session opened, so saving that would undo what's been saved
     * since.
     */
    private fun updateAccount(id: String, change: (Account) -> Account) {
        val stored = accounts[id] ?: return
        val changed = change(stored)
        if (changed != stored) accounts.save(changed, makeCurrent = false)
    }

    // The reading record

    /**
     * Fetches Reading Stats for a year, or all time with null, that the
     * device has no copy of yet, in a sync, so it counts what the journal
     * sends. Offline, the page says it needs a connection.
     */
    suspend fun loadStats(year: Long?) {
        val session = session ?: return
        if (!network.available) return
        if (year != null) session.sync.want(year)
        syncNow()
    }

    /**
     * Records a change to the user's reading record: it shows at once, and
     * goes to the server now when it can, or at the next sync (ADR 0024). A
     * List it makes returns its id here, negative until the feed brings it.
     * Null when there's no account or it couldn't be saved.
     */
    suspend fun change(change: ReadingChange): Long? {
        val session = session ?: return null
        val recorded = try {
            session.store.recordChange(change)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log(Diagnostics.Category.App, "reading change not saved: ${describe(error)}")
            return null
        }
        recorded.resetFiles.forEach(session.player::positionCleared)
        requestSync()
        return recorded.made
    }

    /** Takes Books off Home's Recent Reference, or every Book with null. */
    fun clearRecent(bookIds: Collection<Long>?) {
        val session = session ?: return
        scope.launch {
            try {
                session.store.clearRecent(bookIds)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log(Diagnostics.Category.App, "recent reference not cleared: ${describe(error)}")
            }
        }
    }

    /**
     * Fetches a copy of Reading Stats' Calendar a screen shows, which then
     * reads it with calendarHeatmap, calendarMonth, or calendarDay. A sync
     * may be sending reading the copy should count, so while one runs the
     * fetch waits (AfterSync): the screen asks again once isSyncing is
     * false, as it does when connection comes back Online.
     */
    suspend fun fetchCalendar(key: CalendarCacheKey): CalendarFetch {
        val session = session ?: return CalendarFetch.Offline
        if (connection != Connection.Online) return CalendarFetch.Offline
        if (syncRunning) return CalendarFetch.AfterSync
        val began = nowSeconds()
        return try {
            when (key) {
                is CalendarCacheKey.Heatmap -> session.store.saveCalendar(session.client.statsHeatmap(key.year), key, began)
                is CalendarCacheKey.Month -> session.store.saveCalendar(session.client.statsCalendar(key.year, key.month), key, began)
                is CalendarCacheKey.Day -> session.store.saveCalendar(session.client.statsDay(key.day), key, began)
            }
            CalendarFetch.Fetched
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log(Diagnostics.Category.App, "reading calendar not fetched: ${describe(error)}")
            CalendarFetch.Failed
        }
    }

    // Syncing

    /**
     * Brings the catalog up to date. Failing to reach the server leaves the
     * copy on the device as it is.
     */
    suspend fun syncNow() {
        val session = session ?: return
        if (session.account.id in signingOut) return
        if (!network.available) {
            syncStatus = SyncStatus.Offline
            return
        }
        syncs.run { isCurrent -> sync(session, isCurrent) }
    }

    /**
     * A pull to refresh. It doesn't wait out a long download already running,
     * whose banner says how far it has got: the spinner would turn for
     * minutes, and the sync queued after it would find nothing new.
     */
    suspend fun refresh() {
        val session = session ?: return
        if (downloadProgress != null) return
        // Nor the first copy's, before its first page says how far it has
        // got, or from a server that doesn't count.
        if (syncRunning && session.store.read(::downloadingFirstCopy)) return
        // Asked for by the user, so the server's protocols are asked again
        // too, as after it upgraded.
        protocolCheckedAt.remove(session.account.id)
        syncNow()
    }

    /**
     * One sync of session's catalog. A result the runner has since dropped,
     * after a sign-out or the network going, changes nothing.
     */
    private suspend fun sync(session: AccountSession, isCurrent: () -> Boolean) {
        feedProgress = null
        // Last heard not to answer: asked once first, with nothing else
        // checking while the app is in the background.
        if (!session.client.reachability.allowsRequests) session.client.checkServer()
        val startedAt = addressInUse
        checkProtocol(session)
        try {
            try {
                session.sync.run()
            } catch (error: ApiError) {
                // Turned away for its protocol: the server may have changed
                // what it accepts, so the account asks, and syncs again on
                // the protocol that fits now.
                if (!error.isVersionGap || !checkProtocol(session, force = true)) throw error
                session.sync.run()
            }
            if (!isCurrent()) return
            syncStatus = SyncStatus.Idle
            pickLibraryIfUnpicked(session, isCurrent)
            session.fetchDownloadCovers()
            prefetchCoversIfWanted(session)
            // Once the copy has caught up, never between its pages, where a
            // File moving between Books can be out of both for a moment.
            session.downloads.dropOrphans()
            session.downloads.removeFinished(
                reading = { reader?.bookId }, playing = { session.player.file?.book?.id.takeIf { session.player.isPlaying } },
            )
            session.downloads.refreshReplaced()
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log(Diagnostics.Category.Sync, "sync failed: ${describe(error)}")
            if (!isCurrent()) return
            if (error is ApiError.Unreachable && ServerAddresses.syncAgain(failedAt = startedAt, inUse = addressInUse)) {
                return sync(session, isCurrent)
            }
            record(error, session)
        } finally {
            // A pull that failed partway leaves no progress showing.
            if (isCurrent()) feedProgress = null
        }
    }

    /**
     * When each account last asked its server which app protocols it
     * accepts, this launch, in seconds. Each asks at its first sync of a
     * launch, after an hour ([AppProtocol.RECHECK_AFTER_SECONDS]), after its
     * capabilities change, and when the user refreshes.
     */
    private val protocolCheckedAt = mutableMapOf<String, Double>()

    /**
     * Asks session's server which app protocols it accepts, when that's due
     * or forced, keeps the range with the account, and switches the account
     * to the protocol that fits it now. Returns whether the protocol
     * changed. A server that can't say keeps the account as it is.
     */
    private suspend fun checkProtocol(session: AccountSession, force: Boolean = false): Boolean {
        val accountId = session.account.id
        val checked = protocolCheckedAt[accountId]
        if (!force && checked != null && nowSeconds() - checked < AppProtocol.RECHECK_AFTER_SECONDS) return false
        val info = try {
            session.client.serverInfo()
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log(Diagnostics.Category.Sync, "server info not read: ${describe(error)}")
            return false
        }
        protocolCheckedAt[accountId] = nowSeconds()
        updateAccount(accountId) { it.copy(protocolMin = info.protocolMin, protocolMax = info.protocolMax) }
        val was = session.client.speaks
        val now = AppProtocol.choose(info.protocolMin, info.protocolMax)
        if (now == was) return false
        session.client.speak(now)
        log(Diagnostics.Category.Sync, "the server accepts app protocols ${info.protocolMin} to ${info.protocolMax}, so the account speaks $now, not $was")
        // What the server offers the new protocol, before the sync's first
        // change goes out under it. Without it, the next response says.
        try {
            val listed = AppProtocol.capabilities(session.client.serverInfo().capabilities, now)
            session.capabilities = listed
            updateAccount(accountId) { it.copy(capabilities = listed) }
        } catch (error: CancellationException) {
            throw error
        } catch (_: Exception) {
        }
        return true
    }

    /**
     * Settles the Library an account with none picked on this device opens
     * on, and keeps it as the device's pick.
     */
    private suspend fun pickLibraryIfUnpicked(session: AccountSession, isCurrent: () -> Boolean) {
        val key = accounts.data(session.account.id).libraryKey
        val firstCopy = session.store.takeFirstCopyFinished()
        val default = session.store.read(::defaultLibrary)
        if (!isCurrent()) return
        val id = LibraryChoice.afterSync(settings.long(key), libraryId, firstCopy, default) ?: return
        settings.set(key, id.toString())
        showLibrary(id)
    }

    /**
     * What a failed sync tells the user. Only the server's own refusal of the
     * credential signs the device out.
     */
    private suspend fun record(error: Exception, session: AccountSession) {
        when (error) {
            is ApiError.SignedOut -> handleSignedOut(session)
            is ApiError.ServerReplaced -> handleSignedOut(session, serverReplaced = true)
            is ApiError.Unreachable -> syncStatus = SyncStatus.Offline
            else -> {
                syncStatus = SyncStatus.Failed(error, session.account.serverVersion)
                // The user's role can't read Books anymore: nothing in the
                // copy is theirs to see, nor their Downloads to keep.
                if (error is ApiError.NoAccess) {
                    try {
                        session.store.reconcileAccess(FeedAccess(libraryIds = emptyList(), listIds = emptyList()), force = true)
                        session.downloads.dropOrphans()
                    } catch (failed: CancellationException) {
                        throw failed
                    } catch (failed: Exception) {
                        // The next sync tries again.
                        log(Diagnostics.Category.Sync, "couldn't empty the copy: ${describe(failed)}")
                    }
                }
            }
        }
    }

    // Covers

    private val prefetchesCoversState = mutableStateOf(settings.string(PREFETCH_COVERS) == "true")

    /**
     * Whether to download every cover on Wi-Fi, for every account on this
     * device. Off until the user turns it on.
     */
    var prefetchesCovers: Boolean
        get() = prefetchesCoversState.value
        set(value) {
            prefetchesCoversState.value = value
            settings.set(PREFETCH_COVERS, value.toString())
            val session = session
            if (value && session != null) prefetchCoversIfWanted(session) else stopPrefetching()
        }

    private var prefetching: Job? = null

    /**
     * A sync finished while a prefetch ran, perhaps bringing Books its list
     * of covers predates: it goes over them again when it ends.
     */
    private var prefetchAgain = false

    private fun stopPrefetching() {
        prefetching?.cancel()
        prefetching = null
    }

    /**
     * Downloads every cover that isn't on the device yet while on Wi-Fi, so
     * browsing offline shows them all: each Book's at the grid's size, and
     * each File's own.
     */
    private fun prefetchCoversIfWanted(session: AccountSession) {
        if (!prefetchesCovers || !network.unmetered) return
        if (prefetching != null) {
            prefetchAgain = true
            return
        }
        val grid = CoverCache.gridSize(context)
        prefetching = scope.launch {
            val mine = coroutineContext[Job]
            do {
                prefetchAgain = false
                val covers = session.store.read(::coverKeys)
                withContext(Dispatchers.IO) {
                    for (key in covers) {
                        ensureActive()
                        val size = CoverFiles.sizeAhead(key.owner, grid)
                        if (!session.covers.files.isKept(key, size)) session.covers.files.bytes(key, size)
                    }
                }
            } while (prefetchAgain)
            if (prefetching === mine) prefetching = null
        }
    }

    // Diagnostics

    /**
     * The diagnostics export, for the user to read before sharing it: the log
     * with every server address and credential removed, and titles only when
     * includeTitles.
     */
    suspend fun diagnosticsText(includeTitles: Boolean): String {
        val session = session
        // The account showing first, then every other on this device.
        val all = allAccounts
        val inUse = session?.client?.addressInUse
        val servers = all.flatMap { it.addresses }
        val summaries = all.map { account ->
            val showing = account.id == session?.account?.id
            // A journal that can't be read counts as empty here, as on iOS.
            val pending = unsentChanges(account) ?: 0
            Diagnostics.AccountSummary(
                account.serverVersion, account.capabilities, pending, account.addresses, showing = showing, addressInUse = inUse.takeIf { showing },
                appProtocol = if (showing) session?.client?.speaks ?: account.appProtocol else account.appProtocol,
            )
        }
        return withContext(Dispatchers.IO) {
            val titles = if (includeTitles && session != null) {
                diagnostics.mentioned().let { named -> session.store.read { titles(it, named.books, named.files) } }
            } else {
                null
            }
            diagnostics.export(
                summaries, servers, titles, installation.appVersion, installation.deviceName, "Android ${Build.VERSION.RELEASE}",
            )
        }
    }

    // Last, once everything it touches is made.
    init {
        network = watchNetwork(context) { now -> scope.launch { networkChanged(now) } }
        // Opened from the launcher, the primary account opens before anything
        // shows, so the one the app was on when it ended never does. Made for a
        // worker, the player, or a car, or restored by Android, the app opens
        // the account it was on, so what it was doing for that one carries on.
        val opening = accounts.launching(fromLauncher = opensPrimary) { credentials[it] != null }
        opening?.let { current ->
            if (current.signedOut) {
                signedOutAccount = current
            } else {
                credentials[current.id]?.let { credential -> session = openSessionOrNull(current, credential)?.also { opened -> opened.start() } }
            }
        }
        sessionChanged(AppTab.Home)
        session?.downloads?.networkChanged(downloadNetwork(network))
        log(Diagnostics.Category.App, "launched ${installation.appVersion} on ${installation.deviceName}, Android ${Build.VERSION.RELEASE}")
        ProcessLifecycleOwner.get().lifecycle.addObserver(object : DefaultLifecycleObserver {
            override fun onStart(owner: LifecycleOwner) {
                foreground = true
                reader?.foreground()
                // Downloads WorkManager holds back after failed tries, as
                // through an outage, go again now rather than after its wait.
                session?.downloads?.resume()
                val player = session?.player
                // Not over the reader, which was open as the audio played on.
                if (playingInBackground && reader == null && player?.isPlaying == true && player.file != null) showingPlayer = true
                playingInBackground = false
                // Counted again from now: a place sent as the app came back
                // may still be on its way.
                playerOnScreenChanged()
                // The network may have changed while the app was away.
                checkConnection()
                scope.launch { syncNow() }
            }

            override fun onStop(owner: LifecycleOwner) {
                foreground = false
                // Reading time ends here, and goes on if the reader is still open when the app comes back.
                reader?.background()
                playingInBackground = session?.player?.isPlaying == true
                playerOnScreenChanged()
                if (!carShowing) stopChecking()
                // Changes not sent yet go once there's a network, though the
                // app is in the background by then.
                val session = session ?: return
                scope.launch { if (session.store.read(::sendableCount) > 0) SyncWorker.schedule(context) }
            }
        })
    }

    private companion object {
        const val PREFETCH_COVERS = "prefetchCovers"

        /** How often the address in use is checked while a less preferred one is. */
        val PREFER_FIRST_EVERY = 3.minutes

        val json = Json { ignoreUnknownKeys = true }
    }
}

/**
 * An account removed at sign-in because its server was set up again from
 * scratch, and how many of its changes were never sent.
 */
data class ReplacedAccountNotice(
    /** The new account, which the notice shows on. */
    val accountId: String,
    /** Null when the replaced account's journal couldn't be read. */
    val removedChanges: Int?,
)
