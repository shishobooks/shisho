package com.shishobooks.shisho.core

import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.security.cert.CertificateException
import javax.net.ssl.SSLHandshakeException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ConnectionTest {
    @Test
    fun theNetworkAndTheServerTogetherSayTheConnection() {
        val reachability = ServerReachability()
        val seen = mutableListOf<Connection>()
        reachability.observe { seen += it }
        assertEquals(Connection.Online, reachability.connection)

        reachability.failed(SocketTimeoutException())
        assertEquals(Connection.Unreachable, reachability.connection)
        assertFalse(reachability.allowsRequests)

        reachability.networkChanged(available = false)
        assertEquals(Connection.Offline, reachability.connection, "no network at all says more than an unanswered server")
        reachability.networkChanged(available = true)
        assertEquals(Connection.Unreachable, reachability.connection, "a network back doesn't say the server answers")

        reachability.answered()
        assertEquals(Connection.Online, reachability.connection)
        assertEquals(listOf(Connection.Unreachable, Connection.Offline, Connection.Unreachable, Connection.Online), seen, "only changes are told")
    }

    /** Only a failure that says the server can't be reached counts. */
    @Test
    fun whichFailuresMeanUnreachable() {
        for (error in listOf(UnknownHostException(), ConnectException(), SocketTimeoutException(), IOException("timeout"))) {
            assertTrue(ConnectionRules.meansUnreachable(error), error.toString())
        }
        val untrusted = SSLHandshakeException("no").apply { initCause(CertificateException("Trust anchor for certification path not found.")) }
        for (error in listOf(untrusted, IOException("Canceled"), ApiError.Server(500, "boom"))) {
            assertFalse(ConnectionRules.meansUnreachable(error), error.toString())
        }
        assertEquals<ApiError>(ApiError.UntrustedCertificate, ApiClient.transportError(untrusted))
    }

    /** Only a failure before any connection to the server proves a request never reached it. */
    @Test
    fun whichFailuresMeanARequestNeverReachedTheServer() {
        val untrusted = SSLHandshakeException("no").apply { initCause(CertificateException("Trust anchor for certification path not found.")) }
        for (error in listOf(UnknownHostException(), ConnectException(), untrusted)) {
            assertTrue(ConnectionRules.neverSent(error), error.toString())
        }
        // OkHttp tries a request again on a new connection after one fails,
        // even once it was sent, and throws the last failure with the earlier
        // ones suppressed in it.
        val retried = ConnectException().apply { addSuppressed(IOException("unexpected end of stream")) }
        for (
            error in listOf(
                SocketTimeoutException(), IOException("timeout"), IOException("unexpected end of stream"), IOException("Canceled"), retried,
            )
        ) {
            assertFalse(ConnectionRules.neverSent(error), error.toString())
        }
    }

    @Test
    fun aFileOpensOnlineOrDownloadedOrAlreadyPlaying() {
        assertTrue(ConnectionRules.canOpen(Connection.Online, downloaded = false, playing = false))
        assertTrue(ConnectionRules.canOpen(Connection.Offline, downloaded = true, playing = false))
        assertTrue(ConnectionRules.canOpen(Connection.Unreachable, downloaded = false, playing = true))
        assertFalse(ConnectionRules.canOpen(Connection.Offline, downloaded = false, playing = false))
        assertFalse(ConnectionRules.canOpen(Connection.Unreachable, downloaded = false, playing = false))
    }

    /** Without the server, a grid dims a Book with nothing downloaded, and every Book until what's downloaded is known. */
    @Test
    fun aBookWithNothingDownloadedLooksDimmedOffline() {
        assertFalse(ConnectionRules.dimmed(1, Connection.Online, downloaded = null))
        assertTrue(ConnectionRules.dimmed(1, Connection.Offline, downloaded = null), "not known yet")
        assertTrue(ConnectionRules.dimmed(1, Connection.Unreachable, downloaded = setOf(2)))
        assertFalse(ConnectionRules.dimmed(2, Connection.Unreachable, downloaded = setOf(2)))
    }
}
