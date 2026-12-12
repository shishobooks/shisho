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
    }

    /** Each account says how many of its changes haven't reached its server, in iOS's words. */
    @Test
    fun eachAccountSaysWhatsWaitingToSync() {
        val text = diagnostics.export(
            listOf(Diagnostics.AccountSummary("0.12.0", listOf("stats"), pendingEvents = 3)), emptyList(), titles = null,
            appVersion = "0.1.0 (1)", device = "Pixel", system = "Android 16",
        )
        assertTrue(
            "Account 1: server 0.12.0, protocol ${Installation.APP_PROTOCOL}, capabilities: stats, changes waiting to sync: 3\n" in text,
            text,
        )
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
