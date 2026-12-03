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

    @Test
    fun aFileOpensOnlineOrDownloadedOrAlreadyPlaying() {
        assertTrue(ConnectionRules.canOpen(Connection.Online, downloaded = false, playing = false))
        assertTrue(ConnectionRules.canOpen(Connection.Offline, downloaded = true, playing = false))
        assertTrue(ConnectionRules.canOpen(Connection.Unreachable, downloaded = false, playing = true))
        assertFalse(ConnectionRules.canOpen(Connection.Offline, downloaded = false, playing = false))
        assertFalse(ConnectionRules.canOpen(Connection.Unreachable, downloaded = false, playing = false))
    }
}
