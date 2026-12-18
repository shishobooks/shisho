package com.shishobooks.shisho.core

import kotlinx.coroutines.test.runTest
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

internal class MemoryCredentials : Credentials {
    private val kept = mutableMapOf<String, String>()
    override fun get(accountId: String) = kept[accountId]
    override fun contains(accountId: String) = accountId in kept
    override fun set(accountId: String, credential: String) {
        kept[accountId] = credential
    }

    override fun remove(accountId: String) {
        kept.remove(accountId)
    }
}

internal class MemorySettings : Settings {
    private val kept = mutableMapOf<String, String>()
    override val keys get() = kept.keys.toSet()
    override fun string(key: String) = kept[key]
    override fun set(key: String, value: String?) {
        if (value == null) kept.remove(key) else kept[key] = value
    }
}

private fun account(id: String, server: String = "https://shisho.example.com", userId: Long = 1, instanceId: String = "one", signedOut: Boolean = false) =
    Account(id, server, "robin", userId, "device", "v1.0.0", "r", emptyList(), signedOut, instanceId)

/**
 * A sign-in is the same account only on the same server instance: a server
 * set up again from scratch at the same address hands out the same user ids.
 */
class AccountMatchingTest {
    private fun match(stored: List<Account>, instance: String) = AccountStore.match(stored, "https://shisho.example.com", 1, instance)

    @Test
    fun noStoredAccountIsNew() {
        val stored = listOf(account("a", userId = 2), account("b", server = "https://other.example.com"))
        assertEquals(AccountMatch.New, match(stored, "one"))
    }

    @Test
    fun theSameInstanceIsTheSameAccount() {
        assertEquals(AccountMatch.Same(account("a")), match(listOf(account("a")), "one"))
    }

    @Test
    fun anotherInstanceReplacesTheAccount() {
        assertEquals(AccountMatch.Replaced(account("a")), match(listOf(account("a")), "two"))
    }

    /** An account left behind beside the one that replaced it never replaces it again. */
    @Test
    fun theAccountForThisInstanceWinsOverAnOlderOne() {
        val current = account("b", instanceId = "two")
        assertEquals(AccountMatch.Same(current), match(listOf(account("a"), current), "two"))
    }

    /** Signing in again to a signed-out account finds it at any of its addresses, so its journal is kept. */
    @Test
    fun anAccountIsFoundAtAnyOfItsAddresses() {
        val stored = account("a", server = "http://192.168.1.20:8080").withAddresses(listOf("http://192.168.1.20:8080", "https://shisho.example.com"))
        assertEquals(AccountMatch.Same(stored), match(listOf(stored), "one"))
    }

    /**
     * Another server at a home address of an account with an internet one is
     * someone else's on this network, so signing in to it there makes another
     * account rather than deleting this one. One with only home addresses is
     * still replaced.
     */
    @Test
    fun anotherInstanceAtAHomeAddressOfAnAccountWithAnInternetOneIsAnotherAccount() {
        val home = "http://192.168.1.20:8080"
        val stored = account("a", server = home).withAddresses(listOf(home, "https://shisho.example.com"))
        assertEquals(AccountMatch.New, AccountStore.match(listOf(stored), home, 1, "two"))
        assertEquals(AccountMatch.Replaced(stored), match(listOf(stored), "two"))
        val local = account("b", server = home)
        assertEquals(AccountMatch.Replaced(local), AccountStore.match(listOf(local), home, 1, "two"))
    }
}

/**
 * Before signing in, an address of an account already on this device is
 * offered to that account instead, so no second Device is made for it.
 */
class AddressOfferTest {
    private val signedIn = setOf("a", "b")
    private fun offer(stored: List<Account>, address: String = "https://away.example.com", instance: String = "one", username: String = "Robin") =
        AccountStore.addressOffer(stored, address, instance, username) { it in signedIn }

    @Test
    fun theSameUserOnTheSameServerIsOffered() {
        val home = account("a", server = "http://192.168.1.20:8080")
        assertEquals(home, offer(listOf(home)))
    }

    @Test
    fun anotherServerUserOrAddressAlreadyThereIsNot() {
        val home = account("a", server = "http://192.168.1.20:8080")
        assertNull(offer(listOf(home), instance = "two"))
        assertNull(offer(listOf(home), username = "sam"))
        assertNull(offer(listOf(home), address = "http://192.168.1.20:8080"))
        // An account from before servers had an instance id can't be told apart.
        assertNull(offer(listOf(account("a", instanceId = "")), instance = ""))
    }

    /** Signing in again at the address of an account signed out is to that account, not an offer to another of the user. */
    @Test
    fun anAddressAnotherAccountOfTheUserHasIsNot() {
        val signedOut = account("c", server = "https://away.example.com")
        assertNull(offer(listOf(account("a"), signedOut)))
    }

    /** A signed-out account is signed in to again instead, which finds it at any address. */
    @Test
    fun aSignedOutAccountIsNot() {
        assertNull(offer(listOf(account("a", signedOut = true))))
        assertNull(offer(listOf(account("c"))))
    }
}

class AccountAddressesTest {
    private val root: File = TempFiles.folder("accounts")

    /** An account saved before it could have several addresses opens with its one. */
    @Test
    fun anAccountFromBeforeAddressesHasItsOne() {
        root.mkdirs()
        File(root, "accounts.json").writeText(
            """{"accounts":[{"id":"a","server":"http://nas:8080","username":"robin","userId":1,"deviceId":"d","serverVersion":"v",""" +
                """"thumbnailRenderKey":"r","capabilities":[],"instanceId":"one"}],"currentId":"a"}""",
        )
        val store = AccountStore(root, MemoryCredentials(), MemorySettings(), inBackground = {})
        assertEquals(listOf("http://nas:8080"), store.current?.addresses)
    }

    /** The first address is also kept where an older build reads it, so going back to one loses nothing. */
    @Test
    fun addressesAreKeptAndTheFirstIsTheServer() {
        val store = AccountStore(root, MemoryCredentials(), MemorySettings(), inBackground = {})
        store.save(account("a").withAddresses(listOf("http://nas:8080", "https://shisho.example.com")))
        val again = AccountStore(root, MemoryCredentials(), MemorySettings(), inBackground = {})
        assertEquals(listOf("http://nas:8080", "https://shisho.example.com"), again["a"]?.addresses)
        assertEquals("http://nas:8080", again["a"]?.server)
        assertTrue(File(root, "accounts.json").readText().contains(""""server":"http://nas:8080""""))
    }
}

class AccountStoreTest {
    private val root: File = TempFiles.folder("accounts")
    private val credentials = MemoryCredentials()
    private val settings = MemorySettings()
    private val background = mutableListOf<() -> Unit>()

    private fun store() = AccountStore(root, credentials, settings, inBackground = { background += it })

    private fun fill(store: AccountStore, id: String) {
        val data = store.data(id)
        data.covers.mkdirs()
        data.catalog.writeText("x")
        credentials[id] = "secret"
        settings.set(data.libraryKey, "3")
        settings.set(data.sortKey(3), "title:asc")
        settings.set(data.lookKey, "look")
        settings.set(data.toReadDownloadsKey, "5")
        settings.set(data.currentlyReadingDownloadsKey, "50")
        settings.set(data.speedKey(7), "1.4")
    }

    @Test
    fun accountsAreKeptAcrossLaunches() {
        store().apply {
            save(account("a"))
            save(account("b", userId = 2))
            save(account("a").copy(username = "renamed"), makeCurrent = false)
        }
        val next = store()
        assertEquals(listOf("a", "b"), next.accounts.map { it.id })
        assertEquals("b", next.current?.id)
        assertEquals("renamed", next["a"]?.username)

        next.leaveCurrent()
        assertNull(store().current)
    }

    /** Replacing an account removes everything kept for it, and nothing of another's. */
    @Test
    fun replacingAnAccountRemovesEverythingKeptForIt() {
        val store = store()
        for (id in listOf("old", "other")) fill(store, id)
        store.save(account("old"))
        store.save(account("other", userId = 2))

        assertTrue(store.save(account("new", instanceId = "two"), replacing = account("old")))
        assertEquals(listOf("other", "new"), store.accounts.map { it.id })
        assertEquals("new", store.current?.id)
        assertNull(credentials["old"])
        assertEquals(store.data("other").let { setOf(it.libraryKey, it.sortKey(3), it.lookKey, it.toReadDownloadsKey, it.currentlyReadingDownloadsKey, it.speedKey(7)) }, settings.keys)
        background.forEach { it() }
        assertFalse(store.data("old").folder.exists())
        assertTrue(store.data("other").catalog.exists())
        assertEquals("secret", credentials["other"])
    }

    /** The app ending while a folder is deleted doesn't leave it behind. */
    @Test
    fun removingGoesOnAtTheNextLaunch() {
        val store = store()
        fill(store, "old")
        store.save(account("old"))
        store.save(account("new", instanceId = "two"), replacing = account("old"))
        background.clear()

        store()
        background.forEach { it() }
        assertFalse(store.data("old").folder.exists())
        background.clear()
        store()
        assertEquals(0, background.size)
    }

    /** Unsaved, the account it replaces is still the one on disk. */
    @Test
    fun aReplacementThatCannotBeSavedChangesNothing() {
        val store = store()
        store.save(account("old"))
        root.setWritable(false)
        try {
            assertFalse(store.save(account("new", instanceId = "two"), replacing = account("old")))
        } finally {
            root.setWritable(true)
        }
        assertEquals("old", store.current?.id)
        assertEquals(listOf("old"), store.accounts.map { it.id })
    }

    /** Nor does signing in again to an account that can't be saved. */
    @Test
    fun aSignInThatCannotBeSavedChangesNothing() {
        val store = store()
        store.save(account("a", signedOut = true))
        store.save(account("b", userId = 2))
        root.setWritable(false)
        try {
            assertFalse(store.save(account("a"), replacing = null))
        } finally {
            root.setWritable(true)
        }
        assertEquals("b", store.current?.id)
        assertEquals(true, store["a"]?.signedOut)
    }
}

/**
 * Removing a signed-out account from this device: it leaves the list, and
 * everything kept for it goes, while a signed-in account is signed out first.
 */
class AccountRemovalTest {
    private val root: File = TempFiles.folder("accounts")
    private val credentials = MemoryCredentials()
    private val settings = MemorySettings()
    private val background = mutableListOf<() -> Unit>()

    private fun store() = AccountStore(root, credentials, settings, inBackground = { background += it })

    private fun fill(store: AccountStore, id: String) {
        val data = store.data(id)
        data.covers.mkdirs()
        data.catalog.writeText("x")
        credentials[id] = "secret"
        settings.set(data.libraryKey, "3")
        settings.set(data.sortKey(3), "title:asc")
        settings.set(data.speedKey(7), "1.4")
    }

    @Test
    fun removingASignedOutAccountRemovesItAndEverythingKeptForIt() {
        val store = store()
        for (id in listOf("gone", "kept")) fill(store, id)
        credentials.remove("gone")
        store.save(account("kept"))
        // The sign-in screen for it is showing.
        store.save(account("gone", userId = 2, signedOut = true))

        assertTrue(store.remove("gone"))

        assertEquals(listOf("kept"), store.accounts.map { it.id })
        assertNull(store.current, "the plain sign-in screen shows")
        assertEquals(listOf("kept"), store().accounts.map { it.id }, "kept across launches")
        assertEquals(store.data("kept").let { setOf(it.libraryKey, it.sortKey(3), it.speedKey(7)) }, settings.keys)
        background.forEach { it() }
        assertFalse(store.data("gone").folder.exists())
        assertTrue(store.data("kept").catalog.exists())
        assertEquals("secret", credentials["kept"])
    }

    /** A signed-in account is signed out first; one with no credential here is signed out already. */
    @Test
    fun onlyASignedOutAccountIsRemoved() {
        val store = store()
        fill(store, "in")
        store.save(account("lost", userId = 2), makeCurrent = false)
        store.save(account("in"))

        assertFalse(store.remove("in"))
        assertEquals(listOf("lost", "in"), store.accounts.map { it.id })
        assertEquals("secret", credentials["in"])
        assertTrue(store.data("in").catalog.exists())

        assertTrue(store.remove("lost"), "it has no credential on this device")
        assertEquals("in", store.current?.id)
        assertFalse(store.remove("unknown"))
    }

    /** The app ending while the folder is deleted doesn't leave it behind. */
    @Test
    fun removingGoesOnAtTheNextLaunch() {
        val store = store()
        fill(store, "gone")
        store.save(account("gone", signedOut = true))
        store.remove("gone")
        background.clear()

        store()
        background.forEach { it() }
        assertFalse(store.data("gone").folder.exists())
    }

    /** Unsaved, the account is still on the list, with everything kept for it. */
    @Test
    fun aRemovalThatCannotBeSavedChangesNothing() {
        val store = store()
        fill(store, "gone")
        store.save(account("gone", signedOut = true))
        root.setWritable(false)
        try {
            assertFalse(store.remove("gone"))
        } finally {
            root.setWritable(true)
        }
        assertEquals(listOf("gone"), store.accounts.map { it.id })
        assertEquals("gone", store.current?.id)
        assertEquals("secret", credentials["gone"])
        assertEquals("3", settings.string(store.data("gone").libraryKey))
        assertEquals(0, background.size)
    }

    /**
     * The confirmation says how many changes the account never sent, as
     * Diagnostics counts them, without making a database for one that has
     * none.
     */
    @Test
    fun unsentChangesAreCountedFromTheAccountsDatabase() = runTest {
        val catalog = File(TempFiles.folder("account"), "catalog.sqlite")
        assertEquals(0, unsentChanges(catalog))
        assertFalse(catalog.exists())

        val store = TempFiles.store(catalog.path)
        store.write { db ->
            for (id in listOf("a", "b")) db.execute("INSERT INTO journal (event_id, type, at, payload) VALUES (?, 'bookmark_create', 0, '{}')", id)
        }
        assertEquals(2, unsentChanges(catalog))
    }
}

class AccountSwitchingTest {
    @Test
    fun theFirstOtherAccountStillSignedInTakesOver() {
        val accounts = listOf(account("a"), account("b", signedOut = true), account("c"), account("d"))
        assertEquals("d", AccountSwitching.next("a", accounts) { it != "c" }?.id, "b is signed out, and c has no credential")
        assertNull(AccountSwitching.next("a", accounts.take(2)) { true })
    }

    @Test
    fun theOtherAccountsTheSignInScreenOffers() {
        val accounts = listOf(account("a", signedOut = true), account("c", signedOut = true), account("b"), account("d"))
        assertEquals(
            listOf("b", "c", "d"), AccountSwitching.onSignInScreen(accounts, except = "a") { it != "d" }.map { it.id },
            "signed in first, then signed out, which d is without its credential; not a, whose own sign-in the screen is for",
        )
    }

    /** The primary account takes over first, while it's signed in. */
    @Test
    fun thePrimaryAccountTakesOverFirst() {
        val accounts = listOf(account("a"), account("b"), account("c"))
        assertEquals("c", AccountSwitching.next("a", accounts, primaryId = "c") { true }?.id)
        assertEquals("b", AccountSwitching.next("a", accounts, primaryId = "c") { it != "c" }?.id, "c's credential is gone")
        assertEquals("b", AccountSwitching.next("a", accounts, primaryId = "a") { true }?.id, "a is the one signed out of")
    }

    /** Pressing and holding an account offers to stop it being primary, or with several accounts, to make a signed-in one primary. */
    @Test
    fun whatAnAccountOffersForBeingPrimary() {
        val signedIn = account("a")
        assertEquals(PrimaryAction.Remove, AccountSwitching.primaryAction(signedIn, primaryId = "a", accountCount = 2) { true })
        assertEquals(PrimaryAction.Remove, AccountSwitching.primaryAction(account("a", signedOut = true), primaryId = "a", accountCount = 1) { true })
        assertEquals(PrimaryAction.Make, AccountSwitching.primaryAction(signedIn, primaryId = "b", accountCount = 2) { true })
        assertEquals(PrimaryAction.Make, AccountSwitching.primaryAction(signedIn, primaryId = null, accountCount = 2) { true })
        assertNull(AccountSwitching.primaryAction(signedIn, primaryId = null, accountCount = 1) { true }, "nothing else opens at launch")
        assertNull(AccountSwitching.primaryAction(account("a", signedOut = true), primaryId = null, accountCount = 2) { true })
        assertNull(AccountSwitching.primaryAction(signedIn, primaryId = null, accountCount = 2) { false }, "its credential is gone")
    }

    /** Opened from the launcher with its process still running, the app opens on the primary account unless that would stop what's playing. */
    @Test
    fun whenTheLauncherOpensThePrimaryAccount() {
        val primary = account("a")
        fun opens(primary: Account? = account("a"), playing: Boolean = false, carShowing: Boolean = false, hasCredential: (String) -> Boolean = { true }) =
            AccountSwitching.opensPrimary(primary, playing, carShowing, hasCredential)
        assertTrue(opens())
        assertFalse(opens(primary = null))
        assertFalse(opens(primary = account("a", signedOut = true)))
        assertFalse(opens(hasCredential = { it != primary.id }))
        assertFalse(opens(playing = true))
        assertFalse(opens(carShowing = true))
    }

    @Test
    fun theSignInScreenListsEveryAccountOnceTheLastIsSignedOutOf() {
        // Signing out of the last account leaves the screen empty, with no
        // other way to reach these to sign in again or remove them.
        val accounts = listOf(account("a", signedOut = true), account("b", signedOut = true))
        assertEquals(listOf("a", "b"), AccountSwitching.onSignInScreen(accounts, except = null) { true }.map { it.id })
    }
}

/**
 * The primary account: the one the app opens each time it starts, whichever
 * account it was on when it ended, while it's signed in.
 */
class PrimaryAccountTest {
    private val root: File = TempFiles.folder("accounts")
    private val credentials = MemoryCredentials()
    private val settings = MemorySettings()
    private val background = mutableListOf<() -> Unit>()

    private fun store() = AccountStore(root, credentials, settings, inBackground = { background += it })

    @Test
    fun thePrimaryAccountOpensAtLaunch() {
        val store = store()
        store.save(account("a"))
        store.save(account("b", userId = 2))
        assertTrue(store.setPrimary("a"))
        assertEquals("b", store.current?.id, "making it primary doesn't switch to it")

        val relaunched = store()
        assertEquals("a", relaunched.primary?.id, "kept across launches")
        assertEquals("a", relaunched.launching { true }?.id)
        assertEquals("a", relaunched.current?.id)
        assertEquals("a", store().current?.id, "it's the current account from then on")
    }

    /** Started for a worker, the player, or a car, or restored by Android, the app keeps the account it was on, so what it was doing for that one carries on. */
    @Test
    fun onlyTheLauncherOpensThePrimaryAccount() {
        val store = store()
        store.save(account("a"))
        store.save(account("b", userId = 2))
        store.setPrimary("a")

        assertEquals("b", store().launching(fromLauncher = false) { true }?.id)
        assertEquals("b", store().current?.id)
        assertEquals("a", store().launching(fromLauncher = true) { true }?.id)
    }

    @Test
    fun withoutAPrimaryTheLastAccountOpens() {
        val store = store()
        store.save(account("a"))
        store.save(account("b", userId = 2))
        assertTrue(store.setPrimary("a"))
        assertTrue(store.setPrimary(null), "no other account becomes primary")

        val relaunched = store()
        assertNull(relaunched.primary)
        assertEquals("b", relaunched.launching { true }?.id)
    }

    /** The last account opens instead, and the primary stays marked for signing in again. */
    @Test
    fun aSignedOutPrimaryLeavesTheLastAccount() {
        val store = store()
        store.save(account("a"))
        store.save(account("c", userId = 3))
        store.save(account("b", userId = 2))
        store.setPrimary("a")
        store.save(account("a", signedOut = true), makeCurrent = false)

        assertEquals("b", store().launching { true }?.id)
        store.save(account("a"), makeCurrent = false)
        store.setPrimary("c")
        assertEquals("b", store().launching { it != "c" }?.id, "c's credential is gone")
        assertEquals("c", store().primary?.id)
    }

    @Test
    fun removingThePrimaryAccountLeavesNone() {
        val store = store()
        store.save(account("b", userId = 2))
        store.save(account("gone", signedOut = true), makeCurrent = false)
        store.setPrimary("gone")

        assertTrue(store.remove("gone"))

        assertNull(store.primary)
        assertNull(store().primary)
    }

    /** Signing in to a server set up again makes a new account in place of the old one, which stays primary as the new account. */
    @Test
    fun aReplacedPrimaryAccountPassesItOn() {
        val store = store()
        store.save(account("old"))
        store.save(account("b", userId = 2))
        store.setPrimary("old")

        assertTrue(store.save(account("new", instanceId = "two"), replacing = account("old")))

        assertEquals("new", store.primary?.id)
        assertEquals("new", store().primary?.id)
    }

    @Test
    fun onlyAnAccountOnTheListIsPrimary() {
        val store = store()
        store.save(account("a"))
        assertFalse(store.setPrimary("unknown"))
        assertNull(store.primary)
    }
}
