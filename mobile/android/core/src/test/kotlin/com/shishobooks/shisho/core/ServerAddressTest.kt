package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ServerAddressTest {
    private fun problem(text: String) =
        assertFailsWith<ServerAddress.ProblemException> { ServerAddress.parse(text) }.problem

    @Test
    fun addsHttpsForAnInternetHost() {
        assertEquals("https://shisho.example.com", ServerAddress.parse("shisho.example.com").url)
        assertEquals("https://shisho.example.com", ServerAddress.parse(" https://shisho.example.com/ ").url)
        assertEquals("https://example.com/shisho", ServerAddress.parse("example.com/shisho/?a=b#c").url)
    }

    @Test
    fun addsHttpForALocalHost() {
        assertEquals("http://192.168.1.20:5173", ServerAddress.parse("192.168.1.20:5173").url)
        assertEquals("http://nas.local:3689", ServerAddress.parse("nas.local:3689").url)
        assertEquals("http://nas:3689", ServerAddress.parse("http://nas:3689").url)
        assertEquals("http://[fd12::1]:3689", ServerAddress.parse("[fd12::1]:3689").url)
    }

    @Test
    fun refusesPlainHttpToTheInternet() {
        assertEquals(ServerAddress.Problem.InsecureHttp, problem("http://shisho.example.com"))
        assertEquals(ServerAddress.Problem.InsecureHttp, problem("http://8.8.8.8"))
    }

    @Test
    fun refusesNothingAndNonsense() {
        assertEquals(ServerAddress.Problem.Empty, problem("  "))
        assertEquals(ServerAddress.Problem.Invalid, problem("ftp://example.com"))
    }

    @Test
    fun localHosts() {
        for (host in listOf("localhost", "10.0.0.2", "172.20.1.1", "192.168.0.10", "169.254.3.4", "100.100.1.1", "nas", "box.local", "::1", "fe80::1", "fd12::1")) {
            assertTrue(ServerAddress.isLocal(host), host)
        }
        for (host in listOf("8.8.8.8", "172.32.0.1", "example.com", "2001:db8::1")) {
            assertFalse(ServerAddress.isLocal(host), host)
        }
    }
}
