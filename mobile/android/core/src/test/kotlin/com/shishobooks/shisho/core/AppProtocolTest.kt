package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * Which app protocol each account speaks to its server (ADR 0020, ADR
 * 0037): the newest both accept, so one server that hasn't upgraded holds
 * back only its own account.
 */
class AppProtocolTest {
    @Test
    fun theHighestProtocolBothAccept() {
        assertEquals(2, AppProtocol.choose(1, 2))
        assertEquals(2, AppProtocol.choose(1, 7), "a server newer than the app")
        assertEquals(1, AppProtocol.choose(1, 1), "a server that hasn't upgraded")
        assertEquals(1, AppProtocol.choose(0, 1))
        assertEquals(1, AppProtocol.choose(null, null), "an account from before the app read the range speaks 1, as released apps did")
        assertEquals(1, AppProtocol.choose(1, null))
        // None in common: the newest, so the server's 426 says which side is too old.
        assertEquals(2, AppProtocol.choose(3, 3))
        assertEquals(2, AppProtocol.choose(0, 0))
    }

    @Test
    fun eachAccountKeepsItsOwnProtocol() {
        val account = Account(
            id = "a", server = "http://192.168.1.20:3689", username = "u", userId = 1, deviceId = "d", serverVersion = "0.15.0",
            thumbnailRenderKey = "", capabilities = emptyList(),
        )
        assertEquals(1, account.appProtocol, "one saved before it knew its server's range")
        val upgraded = account.copy(protocolMin = 1, protocolMax = 2)
        assertEquals(2, upgraded.appProtocol)
        assertEquals(1, account.copy(id = "b", protocolMin = 1, protocolMax = 1).appProtocol, "another server that hasn't upgraded")
        // Saved and read back, as every launch does.
        val root = TempFiles.folder("accounts")
        AccountStore(root, MemoryCredentials(), MemorySettings(), inBackground = {}).save(upgraded)
        assertEquals(2, AccountStore(root, MemoryCredentials(), MemorySettings(), inBackground = {})[upgraded.id]?.appProtocol)
    }

    @Test
    fun protocolOnesCapabilitiesAreOfferedFromProtocolTwo() {
        assertEquals(listOf("page_lists", "journal_outcomes"), AppProtocol.capabilities(listOf("page_lists", "journal_outcomes"), 1))
        assertEquals(listOf("page_lists", "journal_outcomes", "new_thing"), AppProtocol.capabilities(listOf("new_thing"), 2))
        assertEquals(listOf("journal_outcomes", "page_lists"), AppProtocol.capabilities(listOf("page_lists"), 2), "none listed twice")
        assertEquals(emptyList(), AppProtocol.capabilities(emptyList(), 1))
    }
}
