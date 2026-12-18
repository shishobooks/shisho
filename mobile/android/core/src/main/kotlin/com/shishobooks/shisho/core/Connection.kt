package com.shishobooks.shisho.core

import java.io.EOFException
import java.io.IOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.security.cert.CertPathValidatorException
import java.security.cert.CertificateException
import javax.net.ssl.SSLException
import javax.net.ssl.SSLPeerUnverifiedException

/** Whether the app can reach an account's server, as every screen shows it. */
enum class Connection {
    Online,

    /** The device has no network at all, as in airplane mode. */
    Offline,

    /**
     * There's a network, but the server didn't answer: a home server away
     * from home, a server that's down, or a VPN that keeps the phone looking
     * connected in airplane mode.
     */
    Unreachable,
}

/**
 * What's known of whether one account's server can be reached, shared by
 * every request on it, from any thread. The device's network comes from
 * network changes; whether the server answers comes from the requests
 * themselves and from a quick check ([ApiClient.checkServer]). While either
 * says no, requests fail at once rather than each waiting out a timeout.
 */
class ServerReachability {
    private val lock = Any()
    private var network = true
    private var answers = true
    private var onChange: ((Connection) -> Unit)? = null

    val connection: Connection get() = synchronized(lock) { current() }

    /** Requests may go to the server. */
    val allowsRequests: Boolean get() = connection == Connection.Online

    /** Called with the new connection whenever it changes, from any thread. */
    fun observe(handler: (Connection) -> Unit) {
        synchronized(lock) { onChange = handler }
    }

    fun networkChanged(available: Boolean) = update { network = available }

    /** The server answered, with anything, even an error. */
    fun answered() = update { answers = true }

    /**
     * A request got no answer: when it says the server can't be reached,
     * later ones don't wait until a check finds it again.
     */
    fun failed(error: Throwable) {
        if (ConnectionRules.meansUnreachable(error)) update { answers = false }
    }

    /** A check found no address answering as the account's server. */
    fun notAnswering() = update { answers = false }

    private fun update(change: () -> Unit) {
        val told = synchronized(lock) {
            val before = current()
            change()
            val after = current()
            if (before == after) null else onChange?.let { it to after }
        }
        told?.let { (handler, after) -> handler(after) }
    }

    private fun current(): Connection = when {
        !network -> Connection.Offline
        answers -> Connection.Online
        else -> Connection.Unreachable
    }
}

object ConnectionRules {
    /**
     * Whether a File can be opened: with the server, or from its Download,
     * or because it's already playing.
     */
    fun canOpen(connection: Connection, downloaded: Boolean, playing: Boolean): Boolean =
        connection == Connection.Online || downloaded || playing

    /**
     * Whether a grid dims a Book: without the server, one with nothing
     * downloaded, and every one until what's downloaded is known.
     */
    fun dimmed(bookId: Long, connection: Connection, downloaded: Set<Long>?): Boolean =
        connection != Connection.Online && downloaded?.contains(bookId) != true

    /**
     * Whether a request's failure says the server can't be reached now,
     * rather than, say, that its certificate isn't trusted.
     */
    fun meansUnreachable(error: Throwable): Boolean {
        if (isUntrusted(error)) return false
        return error is UnknownHostException || error is SocketException || error is SocketTimeoutException ||
            error is EOFException || error is SSLException ||
            // OkHttp's own: a connection lost partway, or a whole call timed out.
            (error is IOException && (error.message?.startsWith("unexpected end of stream") == true || error.message == "timeout"))
    }

    /**
     * Whether a request that failed with error never reached the server: no
     * connection to it was made, as when the device has no network. A
     * timeout or a connection lost can come after the server read it. OkHttp
     * tries a request again after such a failure, even once it was sent, and
     * throws the last failure with the earlier ones suppressed in it, so
     * every one of them has to say so.
     */
    fun neverSent(error: Throwable): Boolean = noConnection(error) && error.suppressed.all(::noConnection)

    private fun noConnection(error: Throwable): Boolean =
        error is UnknownHostException || error is ConnectException || error is NoRouteToHostException || isUntrusted(error)

    /** Whether a request failed because the server's certificate isn't trusted. */
    fun isUntrusted(error: Throwable): Boolean =
        error is SSLPeerUnverifiedException ||
            (error is SSLException && generateSequence(error.cause) { it.cause }.take(8).any { it is CertificateException || it is CertPathValidatorException })
}
