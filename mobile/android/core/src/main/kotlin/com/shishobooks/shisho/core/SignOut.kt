package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.time.Duration
import kotlin.time.Duration.Companion.seconds

/**
 * What signing out sends before the account forgets its credential
 * (`AppModel.signOut`), as on iOS: the journal, once, only with a network
 * and something to send, and never for longer than a limit, so a server
 * that doesn't answer can't hold signing out up. What isn't sent stays in
 * the account's journal for signing in again.
 */
object SignOutRules {
    /**
     * How long signing out waits for unsent changes to reach the server. A
     * debug build the harness launched waits longer, since a CI emulator
     * can stall for about ten seconds and the flow checks the send.
     */
    fun sendLimit(launchedByHarness: Boolean): Duration = if (launchedByHarness) 30.seconds else 8.seconds

    /** How sending before signing out went. */
    sealed interface Sent {
        /** No network, or nothing to send. */
        data object NotTried : Sent

        data object All : Sent

        /** The limit passed first; what wasn't sent stays. */
        data object TimedOut : Sent

        data class Failed(val error: Exception) : Sent

        /** The journal couldn't be read to count what's waiting. */
        data class NotCounted(val error: Exception) : Sent
    }

    /**
     * Sends with send when there's a network and pending counts something,
     * giving up after limit.
     */
    suspend fun send(networkAvailable: Boolean, limit: Duration, pending: suspend () -> Int, send: suspend () -> Unit): Sent {
        if (!networkAvailable) return Sent.NotTried
        val count = try {
            pending()
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            return Sent.NotCounted(error)
        }
        if (count <= 0) return Sent.NotTried
        return try {
            withTimeoutOrNull(limit) {
                send()
                Sent.All
            } ?: Sent.TimedOut
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            Sent.Failed(error)
        }
    }
}
