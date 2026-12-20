package com.shishobooks.shisho.core

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.io.File
import java.io.IOException
import java.nio.file.Files
import java.nio.file.StandardCopyOption

/** One account on one server that this installation signed in to. */
@Serializable
data class Account(
    /** The account's id on this installation, which names its folder. */
    val id: String,
    /**
     * The account's first Server Address, with no slash at its end, kept
     * beside [addresses] so a build from before an account had several still
     * finds it. Every write keeps it the first of them.
     */
    val server: String,
    val username: String,
    val userId: Long,
    val deviceId: String,
    /** The Shisho release the server ran when it was last heard from. */
    val serverVersion: String,
    val thumbnailRenderKey: String,
    val capabilities: List<String>,
    /**
     * The server ended the Device's sign-in (revoked, or the user was
     * deactivated). The account keeps its data until it signs in again.
     */
    val signedOut: Boolean = false,
    /**
     * The server's instance id, which tells it apart from another server set
     * up again from scratch at the same address.
     */
    val instanceId: String = "",
    /**
     * The account's Server Addresses as saved, in order of preference, or
     * empty for an account saved with only [server]. Read through
     * [addresses].
     */
    @SerialName("addresses") private val savedAddresses: List<String> = emptyList(),
    /**
     * The app protocols the server accepts, from its server info, or null
     * for an account from before the app read them. The account speaks the
     * highest both sides accept ([AppProtocol.choose]).
     */
    val protocolMin: Long? = null,
    val protocolMax: Long? = null,
) {
    /** The protocol the account speaks to its server. */
    val appProtocol: Int get() = AppProtocol.choose(protocolMin, protocolMax)

    /**
     * The addresses the account reaches its server at, in order of
     * preference: at least one. An account saved before it could have
     * several has its one.
     */
    val addresses: List<String> get() = savedAddresses.ifEmpty { listOf(server) }

    /** The account with addresses in their place, the first kept as [server] too. */
    fun withAddresses(addresses: List<String>): Account {
        require(addresses.isNotEmpty()) { "an account needs an address" }
        return copy(server = addresses.first(), savedAddresses = addresses)
    }
}

/** How a sign-in relates to the accounts already on this installation. */
sealed interface AccountMatch {
    /** No account for this user on this server yet. */
    data object New : AccountMatch

    /** The account signed in to before, to keep using with its data. */
    data class Same(val account: Account) : AccountMatch

    /**
     * An account for the same address and user id on another server
     * instance: the server was set up again from scratch, so this is a new
     * account, and the old one's data is for a server that's gone.
     */
    data class Replaced(val account: Account) : AccountMatch
}

/** A credential couldn't be kept on this device. */
class CredentialNotKept(cause: Throwable? = null) : Exception("the credential couldn't be kept", cause)

/** Where each account's credential is kept, encrypted. */
interface Credentials {
    operator fun get(accountId: String): String?

    /** Whether a credential is kept, found without decrypting it. */
    operator fun contains(accountId: String): Boolean

    /** Keeps credential, throwing [CredentialNotKept] when it can't. */
    operator fun set(accountId: String, credential: String)

    fun remove(accountId: String)
}

/** The app's settings on this device, by key. */
interface Settings {
    val keys: Set<String>
    fun string(key: String): String?
    fun set(key: String, value: String?)

    fun long(key: String): Long? = string(key)?.toLongOrNull()
    fun remove(key: String) = set(key, null)
}

/**
 * Everything this installation keeps for one account, so removing the
 * account removes all of it. Something new kept per account adds its
 * location or settings key here, and removal follows.
 */
class AccountData(private val root: File, val accountId: String) {
    /** The folder holding the account's database and covers. */
    val folder: File get() = File(root, accountId)

    /** The account's database. */
    val catalog: File get() = File(folder, "catalog.sqlite")

    /** The account's covers. */
    val covers: File get() = File(folder, "covers")

    /**
     * The account's Downloads, and what an interrupted transfer carries on
     * from. In the app's own files, which the system never clears.
     */
    val downloads: File get() = File(folder, "downloads")

    // The account's settings on this device, by key.

    /** The Library picked. */
    val libraryKey: String get() = "library.$accountId"

    /** The order picked for a Library, or 0 for every Library. */
    fun sortKey(libraryId: Long): String = "$sortKeyPrefix$libraryId"
    private val sortKeyPrefix get() = "sort.$accountId."

    /** The account's color and icon. */
    val lookKey: String get() = "look.$accountId"

    /** The audiobook File last open in the player, opened again, paused, at launch. */
    val lastFileKey: String get() = "player.lastFile.$accountId"

    /** A File's own speed on this device (`PlayerSettings.rate`). */
    fun speedKey(fileId: Long): String = "$speedKeyPrefix$fileId"
    private val speedKeyPrefix get() = "player.speed.$accountId.file."

    /** The Books from the top of To Read downloaded since they came into it (`ToReadDownloads`). */
    val toReadDownloadsKey: String get() = "$TO_READ_DOWNLOADS_PREFIX$accountId"

    /** The Files downloaded since they became the ones Currently Reading's Books are read in (`CurrentlyReadingDownloads`). */
    val currentlyReadingDownloadsKey: String get() = "$CURRENTLY_READING_DOWNLOADS_PREFIX$accountId"

    /** Deletes the account's folder, its credential, and its settings. */
    fun remove(credentials: Credentials, settings: Settings) {
        removeFolder()
        removeCredentialAndSettings(credentials, settings)
    }

    /** Deletes the account's folder, which can hold thousands of covers. */
    fun removeFolder() {
        folder.deleteRecursively()
    }

    fun removeCredentialAndSettings(credentials: Credentials, settings: Settings) {
        credentials.remove(accountId)
        val exact = setOf(libraryKey, lookKey, lastFileKey, toReadDownloadsKey, currentlyReadingDownloadsKey)
        for (key in settings.keys) {
            if (key in exact || key.startsWith(sortKeyPrefix) || key.startsWith(speedKeyPrefix)) settings.remove(key)
        }
    }

    companion object {
        /** What each account's [toReadDownloadsKey] starts with. */
        const val TO_READ_DOWNLOADS_PREFIX = "downloads.toRead."

        /** What each account's [currentlyReadingDownloadsKey] starts with. */
        const val CURRENTLY_READING_DOWNLOADS_PREFIX = "downloads.currentlyReading."
    }
}

/**
 * The accounts this installation signed in to, in a file under root.
 * Credentials stay in [credentials], never here.
 */
class AccountStore(
    private val root: File,
    private val credentials: Credentials,
    private val settings: Settings,
    /** Runs work that deletes a removed account's folders, off the main thread. */
    private val inBackground: (() -> Unit) -> Unit,
    private val log: (String) -> Unit = {},
) {
    @Serializable
    private data class Index(
        val accounts: List<Account> = emptyList(),
        val currentId: String? = null,
        /** The account opened each time the app starts, while it's signed in. */
        val primaryId: String? = null,
        /** Accounts removed whose folders may not all be deleted yet. */
        val removing: List<String> = emptyList(),
    )

    private val file = File(root, "accounts.json")
    private var index = readIndex()

    init {
        // Deleting a removed account's folder goes on in the background, so
        // ending the app can cut it short. What's left is deleted now, and an
        // account stays listed until a launch finds its folder gone.
        val left = index.removing.filter { data(it).folder.exists() }
        if (left != index.removing) {
            index = index.copy(removing = left)
            write()
        }
        if (left.isNotEmpty()) inBackground { left.forEach { data(it).removeFolder() } }
    }

    private fun readIndex(): Index = try {
        json.decodeFromString(Index.serializer(), file.readText())
    } catch (_: IOException) {
        Index()
    } catch (error: IllegalArgumentException) {
        log("couldn't read the accounts: ${describe(error)}")
        Index()
    }

    val accounts: List<Account> get() = index.accounts

    val current: Account? get() = index.accounts.firstOrNull { it.id == index.currentId }

    /**
     * The account the app opens each time it starts, whichever it was on when
     * it ended, so other accounts stay open only while the app is.
     */
    val primary: Account? get() = index.accounts.firstOrNull { it.id == index.primaryId }

    /**
     * Makes the account with id the primary one, or with null leaves none,
     * and whether that reached the disk. Only an account on the list can be.
     */
    fun setPrimary(id: String?): Boolean {
        if (id != null && this[id] == null) return false
        val before = index
        index = index.copy(primaryId = id)
        if (!write()) {
            index = before
            return false
        }
        return true
    }

    /**
     * The account to open as the app starts: opened from the launcher, the
     * primary one while it's signed in, made current, or else the current one.
     * Started for a worker, the player, or a car, or restored by Android, the
     * current one, so what the app was doing for it carries on.
     */
    fun launching(fromLauncher: Boolean = true, hasCredential: (String) -> Boolean): Account? {
        val primary = primary
        if (fromLauncher && primary != null && primary.id != index.currentId && !AccountSwitching.isSignedOut(primary, hasCredential)) {
            index = index.copy(currentId = primary.id)
            write()
        }
        return current
    }

    operator fun get(id: String): Account? = index.accounts.firstOrNull { it.id == id }

    fun data(id: String) = AccountData(root, id)

    /**
     * The account a sign-in to a user on a server is, so signing in again
     * reuses its database.
     */
    fun match(server: String, userId: Long, instanceId: String): AccountMatch = match(index.accounts, server, userId, instanceId)

    /** Saves account, and whether that reached the disk. */
    fun save(account: Account, makeCurrent: Boolean = true): Boolean {
        val known = index.accounts.any { it.id == account.id }
        index = index.copy(
            accounts = if (known) index.accounts.map { if (it.id == account.id) account else it } else index.accounts + account,
            currentId = if (makeCurrent) account.id else index.currentId,
        )
        return write()
    }

    /**
     * Saves the account a sign-in opened as the current one, in place of
     * replacing when it's set, in one write, then deletes everything kept for
     * replacing. If the write fails, nothing changes, in memory or on disk,
     * and it returns false.
     */
    fun save(account: Account, replacing: Account?): Boolean {
        val before = index
        index = index.copy(
            accounts = index.accounts.filter { it.id != replacing?.id },
            // The account in its place takes over as primary.
            primaryId = if (replacing != null && index.primaryId == replacing.id) account.id else index.primaryId,
            removing = index.removing + listOfNotNull(replacing?.id),
        )
        if (!save(account)) {
            index = before
            return false
        }
        if (replacing != null) deleteData(replacing.id)
        return true
    }

    /**
     * Removes a signed-out account from this device: the list drops it, in
     * one write, then everything kept for it is deleted, unsent changes
     * included. A signed-in account isn't removed, since it's signed out
     * first. If the write fails, nothing changes, in memory or on disk, and
     * it returns false.
     */
    fun remove(id: String): Boolean {
        val account = this[id] ?: return false
        if (!AccountSwitching.isSignedOut(account, credentials::contains)) return false
        val before = index
        index = index.copy(
            accounts = index.accounts.filter { it.id != id },
            currentId = index.currentId.takeIf { it != id },
            primaryId = index.primaryId.takeIf { it != id },
            removing = index.removing + id,
        )
        if (!write()) {
            index = before
            return false
        }
        deleteData(id)
        return true
    }

    /**
     * Deletes what's kept for an account the list no longer has. Nothing
     * opens its folder again, and deleting what may be thousands of covers
     * needn't hold anything up. It's listed as removing, so ending the app
     * before this finishes is caught at the next launch.
     */
    private fun deleteData(id: String) {
        val removed = data(id)
        removed.removeCredentialAndSettings(credentials, settings)
        inBackground { removed.removeFolder() }
    }

    /** Stops using the current account, keeping its data for signing in again. */
    fun leaveCurrent() {
        index = index.copy(currentId = null)
        write()
    }

    private fun write(): Boolean = try {
        root.mkdirs()
        val next = File(root, "accounts.json.new")
        next.writeText(json.encodeToString(Index.serializer(), index))
        Files.move(next.toPath(), file.toPath(), StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE)
        true
    } catch (error: IOException) {
        log("couldn't save the accounts: ${describe(error)}")
        false
    }

    companion object {
        private val json = Json { ignoreUnknownKeys = true }

        /**
         * The account for a user on a server: the one with the address among
         * its addresses and the same user id, unless it was made on another
         * instance of the server.
         */
        fun match(accounts: List<Account>, server: String, userId: Long, instanceId: String): AccountMatch {
            val candidates = accounts.filter { server in it.addresses && it.userId == userId }
            // The account for this very instance wins over one it replaced.
            candidates.firstOrNull { it.instanceId == instanceId }?.let { return AccountMatch.Same(it) }
            // Another instance at a local address of an account with one on
            // the internet is someone else's server on this network, as it is
            // for a check, so the sign-in makes another account.
            return candidates.firstOrNull { ServerAddresses.replacedAt(server, it.addresses) }?.let { AccountMatch.Replaced(it) } ?: AccountMatch.New
        }

        /**
         * The account a sign-in at address is offered to, before it's made,
         * as another of its Server Addresses rather than a second account: the
         * one signed in on this device for the same user on the same server
         * instance (which an account from before servers had one can't be
         * told by), that doesn't have the address yet. A signed-out one is
         * signed in to again instead, which finds it at any address. The
         * username is told by its spelling, ignoring case, since the user id
         * is only known once signed in.
         */
        fun addressOffer(accounts: List<Account>, address: String, instanceId: String, username: String, hasCredential: (String) -> Boolean): Account? {
            if (instanceId.isEmpty()) return null
            return offerable(accounts, address, username, hasCredential).firstOrNull { it.instanceId == instanceId }
        }

        /**
         * The accounts signed in for username that could be offered address,
         * which a sign-in asks the address about only when there are any, so
         * a first sign-in doesn't wait on it. None when one for the user
         * already has it, even signed out, since the sign-in is to that one.
         */
        fun offerable(accounts: List<Account>, address: String, username: String, hasCredential: (String) -> Boolean): List<Account> {
            val users = accounts.filter { it.username.equals(username.trim(), ignoreCase = true) }
            if (users.any { address in it.addresses }) return emptyList()
            return users.filter { !AccountSwitching.isSignedOut(it, hasCredential) }
        }
    }
}

/**
 * Which account takes over when one's sign-in ends, by the user signing out
 * or by the server ending it, so the user's other libraries stay in reach,
 * and which the sign-in screen offers instead of signing in.
 */
object AccountSwitching {
    /**
     * The accounts signed in on this device, other than except, in order: not
     * signed out, with their credential still kept.
     */
    fun signedIn(accounts: List<Account>, except: String?, hasCredential: (String) -> Boolean): List<Account> =
        accounts.filter { it.id != except && !isSignedOut(it, hasCredential) }

    /**
     * The accounts the sign-in screen lists, other than except, whose own
     * sign-in it's for: those signed in, to open, then those signed out, to
     * sign in to again or remove. Once the last account is signed out of,
     * the screen is the only way to reach them.
     */
    fun onSignInScreen(accounts: List<Account>, except: String?, hasCredential: (String) -> Boolean): List<Account> =
        accounts.filter { it.id != except }.sortedBy { isSignedOut(it, hasCredential) }

    /**
     * Whether account is signed out on this device: the server or the user
     * ended its sign-in, or its credential is gone. Only such an account can
     * be removed.
     */
    fun isSignedOut(account: Account, hasCredential: (String) -> Boolean): Boolean = account.signedOut || !hasCredential(account.id)

    /**
     * The account to open after ended's sign-in ends, or null for none: the
     * primary one while it's signed in, or else the first signed in.
     */
    fun next(after: String, accounts: List<Account>, primaryId: String? = null, hasCredential: (String) -> Boolean): Account? {
        val others = signedIn(accounts, after, hasCredential)
        return others.firstOrNull { it.id == primaryId } ?: others.firstOrNull()
    }

    /**
     * What pressing and holding account offers for being primary: to stop
     * being primary, or, with several accounts, to become it while signed in.
     * Null for neither, as with one account there's nothing else to open at
     * launch.
     */
    fun primaryAction(account: Account, primaryId: String?, accountCount: Int, hasCredential: (String) -> Boolean): PrimaryAction? = when {
        account.id == primaryId -> PrimaryAction.Remove
        accountCount > 1 && !isSignedOut(account, hasCredential) -> PrimaryAction.Make
        else -> null
    }

    /**
     * Whether the app, opened from the launcher with its process still
     * running, as after it's swiped away from the recent apps, opens as a new
     * process would, on the primary account: not one signed out, and not
     * while audio plays or a car shows the library, which that would stop.
     */
    fun opensPrimary(primary: Account?, playing: Boolean, carShowing: Boolean, hasCredential: (String) -> Boolean): Boolean =
        primary != null && !isSignedOut(primary, hasCredential) && !playing && !carShowing
}

/** What pressing and holding an account offers for being primary. */
enum class PrimaryAction { Make, Remove }

/**
 * How many changes an account's database holds that never reached the
 * server, as Diagnostics counts them: 0 when it has no database, which this
 * doesn't make.
 */
suspend fun unsentChanges(catalog: File): Int {
    if (!catalog.exists()) return 0
    val store = CatalogStore(catalog.path)
    try {
        return store.read(::pendingCount)
    } finally {
        store.close()
    }
}
