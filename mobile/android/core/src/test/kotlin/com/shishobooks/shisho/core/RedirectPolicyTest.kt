package com.shishobooks.shisho.core

import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The app's requests carry a password or a credential, so a redirect may
 * only keep them on the same server: the same host and port, or the same
 * host moving from HTTP to HTTPS.
 */
class RedirectPolicyTest {
    private fun allows(from: String, to: String) = RedirectPolicy.allows(from.toHttpUrl(), to.toHttpUrl())

    @Test
    fun allowsTheSameServer() {
        assertTrue(allows("https://books.example.com/mobile/sign-in", "https://books.example.com/shisho/mobile/sign-in"))
        assertTrue(allows("http://nas.local:3689/mobile/sign-in", "http://nas.local:3689/mobile/sign-in/"))
        assertTrue(allows("https://Books.Example.com/a", "https://books.example.com:443/b"))
    }

    @Test
    fun allowsUpgradingToHttps() {
        assertTrue(allows("http://books.example.com/mobile/sign-in", "https://books.example.com/mobile/sign-in"))
    }

    @Test
    fun refusesAnotherServer() {
        assertFalse(allows("https://books.example.com/mobile/sign-in", "https://evil.example.net/mobile/sign-in"))
        assertFalse(allows("https://books.example.com/a", "https://books.example.com:8443/a"))
        assertFalse(allows("http://nas.local:3689/a", "http://nas.local:3690/a"))
    }

    @Test
    fun refusesDowngradingToHttp() {
        assertFalse(allows("https://books.example.com/a", "http://books.example.com/a"))
    }

    @Test
    fun aFollowedRedirectKeepsTheCredential() {
        val request = Request.Builder().url("http://books.example.com/mobile/changes").header("Authorization", "Bearer secret").build()
        val followed = assertNotNull(RedirectPolicy.follow(request, 301, "https://books.example.com/mobile/changes"))
        assertEquals("Bearer secret", followed.header("Authorization"))
        assertNull(RedirectPolicy.follow(request, 301, "https://evil.example.net/"))
        assertNull(RedirectPolicy.follow(request, 304, "https://books.example.com/"))
    }

    @Test
    fun onlyA307Or308RepeatsTheBody() {
        val request = Request.Builder().url("http://books.example.com/mobile/sign-in").post("{}".toRequestBody()).build()
        assertEquals("POST", RedirectPolicy.follow(request, 308, "https://books.example.com/mobile/sign-in")?.method)
        assertEquals("GET", RedirectPolicy.follow(request, 303, "/")?.method)
    }
}
