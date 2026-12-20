package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class DiagnosticsTest {
    private val diagnostics = Diagnostics(TempFiles.folder("diagnostics"))

    @Test
    fun theExportNamesNoServerOrCredential() {
        diagnostics.log(Diagnostics.Category.Sync, "sync failed: http://shisho.lan:8080/api Bearer abc.def 192.168.1.20:80 fe80::1 shisho.lan")
        val text = diagnostics.export(
            listOf(Diagnostics.AccountSummary("0.12.0", emptyList(), pendingEvents = 0)), listOf("http://shisho.lan:8080"), titles = null,
            appVersion = "0.1.0 (1)", device = "Pixel", system = "Android 16",
        )
        for (secret in listOf("shisho.lan", "abc.def", "192.168.1.20", "fe80")) assertFalse(secret in text, secret)
        assertTrue("server 0.12.0" in text)
        assertTrue("[sync]" in text)
        assertTrue("App: 0.1.0 (1), protocols 1 to 2\n" in text, "the protocols it speaks")
    }

    /** Each account says how many of its changes haven't reached its server, in iOS's words. */
    @Test
    fun eachAccountSaysWhatsWaitingToSync() {
        val text = diagnostics.export(
            listOf(Diagnostics.AccountSummary("0.12.0", listOf("stats"), pendingEvents = 3, appProtocol = 2)), emptyList(), titles = null,
            appVersion = "0.1.0 (1)", device = "Pixel", system = "Android 16",
        )
        assertTrue(
            "Account 1: server 0.12.0, protocol 2, capabilities: stats, changes waiting to sync: 3\n" in text,
            text,
        )
    }

    /**
     * Each account lists its addresses by place and kind, never by the
     * address itself, and the account showing says which is in use.
     */
    @Test
    fun eachAccountListsItsAddresses() {
        val home = "http://192.168.1.20:8080"
        val away = "https://books.example.com"
        val text = diagnostics.export(
            listOf(
                Diagnostics.AccountSummary("0.12.0", emptyList(), 0, addresses = listOf(home, away), showing = true, addressInUse = away),
                Diagnostics.AccountSummary("0.12.0", emptyList(), 0, addresses = listOf(away), showing = true, addressInUse = null),
                Diagnostics.AccountSummary("0.12.0", emptyList(), 0, addresses = listOf(home)),
            ),
            listOf(home, away), titles = null, appVersion = "0.1.0 (1)", device = "Pixel", system = "Android 16",
        )
        assertTrue("changes waiting to sync: 0, addresses: address 1 (local), address 2 (internet), in use: address 2\n" in text, text)
        assertTrue("addresses: address 1 (internet), in use: none answering\n" in text, text)
        assertTrue("Account 3: server 0.12.0, protocol 1, capabilities: none beyond the protocol's, changes waiting to sync: 0, addresses: address 1 (local)\n" in text, text)
        assertFalse("books.example.com" in text)
    }

    @Test
    fun titlesAreIncludedOnlyWhenGiven() {
        diagnostics.log(Diagnostics.Category.App, "book 3 and file 12 and book 3")
        assertEquals(Diagnostics.Mentioned(setOf(3), setOf(12)), diagnostics.mentioned())
        fun export(titles: Map<String, String>?) = diagnostics.export(emptyList(), emptyList(), titles, "1", "d", "s")
        assertFalse("Dune" in export(null))
        assertTrue("book 3: Dune" in export(mapOf("book 3" to "Dune")))
    }

    @Test
    fun aLongLogKeepsItsNewerHalf() {
        val line = "x".repeat(1000)
        repeat(600) { diagnostics.log(Diagnostics.Category.App, "$it $line") }
        val text = diagnostics.contents()
        assertTrue(text.length < Diagnostics.MAX_BYTES + 2000)
        assertTrue("] 599 " in text)
        assertFalse("] 0 " in text)
    }
}
