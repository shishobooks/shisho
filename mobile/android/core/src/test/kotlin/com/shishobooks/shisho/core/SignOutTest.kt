package com.shishobooks.shisho.core

import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertSame
import kotlin.time.Duration.Companion.seconds

/** What signing out sends before the account forgets its credential, as on iOS. */
class SignOutTest {
    @Test
    fun itWaitsLongerOnlyForTheHarness() {
        assertEquals(8.seconds, SignOutRules.sendLimit(launchedByHarness = false))
        assertEquals(30.seconds, SignOutRules.sendLimit(launchedByHarness = true))
    }

    @Test
    fun withoutANetworkNothingIsCountedOrSent() = runTest {
        var asked = 0
        val sent = SignOutRules.send(networkAvailable = false, limit = 8.seconds, pending = { asked++; 3 }, send = { asked++ })
        assertSame(SignOutRules.Sent.NotTried, sent)
        assertEquals(0, asked)
    }

    @Test
    fun withNothingPendingNothingIsSent() = runTest {
        var sends = 0
        val sent = SignOutRules.send(networkAvailable = true, limit = 8.seconds, pending = { 0 }, send = { sends++ })
        assertSame(SignOutRules.Sent.NotTried, sent)
        assertEquals(0, sends)
    }

    @Test
    fun pendingChangesAreSent() = runTest {
        var sends = 0
        val sent = SignOutRules.send(networkAvailable = true, limit = 8.seconds, pending = { 2 }, send = { sends++ })
        assertSame(SignOutRules.Sent.All, sent)
        assertEquals(1, sends)
    }

    /** A server that doesn't answer holds signing out up only as long as the limit. */
    @Test
    fun aSendThatDoesntFinishIsAbandonedAtTheLimit() = runTest {
        val sent = SignOutRules.send(networkAvailable = true, limit = 8.seconds, pending = { 2 }, send = { awaitCancellation() })
        assertSame(SignOutRules.Sent.TimedOut, sent)
        assertEquals(8_000L, currentTime)
    }

    @Test
    fun aSendThatFailsSaysWhy() = runTest {
        val error = ApiError.Unreachable("timed out")
        val sent = SignOutRules.send(networkAvailable = true, limit = 8.seconds, pending = { 2 }, send = { throw error })
        assertSame(error, assertIs<SignOutRules.Sent.Failed>(sent).error)
    }

    @Test
    fun changesThatCantBeCountedArentSent() = runTest {
        var sends = 0
        val sent = SignOutRules.send(networkAvailable = true, limit = 8.seconds, pending = { throw IllegalStateException("disk") }, send = { sends++ })
        assertIs<SignOutRules.Sent.NotCounted>(sent)
        assertEquals(0, sends)
    }
}
