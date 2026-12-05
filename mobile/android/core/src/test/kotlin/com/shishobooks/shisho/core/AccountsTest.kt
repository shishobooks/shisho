package com.shishobooks.shisho.core

import java.io.File
import java.nio.file.Files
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
}

class AccountStoreTest {
    private val root: File = Files.createTempDirectory("accounts").toFile()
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
        assertEquals(store.data("other").let { setOf(it.libraryKey, it.sortKey(3), it.lookKey, it.toReadDownloadsKey, it.speedKey(7)) }, settings.keys)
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

class AccountSwitchingTest {
    @Test
    fun theFirstOtherAccountStillSignedInTakesOver() {
        val accounts = listOf(account("a"), account("b", signedOut = true), account("c"), account("d"))
        assertEquals("d", AccountSwitching.next("a", accounts) { it != "c" }?.id, "b is signed out, and c has no credential")
        assertNull(AccountSwitching.next("a", accounts.take(2)) { true })
    }

    @Test
    fun theOtherAccountsTheSignInScreenOffers() {
        val accounts = listOf(account("a", signedOut = true), account("b"), account("c", signedOut = true), account("d"))
        assertEquals(listOf("b"), AccountSwitching.signedIn(accounts, except = "a") { it != "d" }.map { it.id })
    }
}
