package com.shishobooks.shisho.core

import com.shishobooks.shisho.core.ServerAddresses.Answer
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Which of an account's Server Addresses the app uses, and how the account is named by them (#1127). */
class ServerAddressesTest {
    private val home = "http://192.168.1.20:8080"
    private val away = "https://books.example.com"
    private val tailnet = "http://100.64.0.7:5173"

    // Choosing

    @Test
    fun theMostPreferredAddressThatAnswersAsTheServerIsUsed() {
        assertEquals(ServerAddresses.Choice.Use(home), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.Same, away to Answer.Same)))
        assertEquals(ServerAddresses.Choice.Use(away), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.None, away to Answer.Same)))
        assertEquals(
            ServerAddresses.Choice.Use(away),
            ServerAddresses.choose(listOf(home, tailnet, away), mapOf(home to Answer.Other, tailnet to Answer.None, away to Answer.Same)),
        )
    }

    @Test
    fun noAnswerIsNoneInUse() {
        assertEquals(ServerAddresses.Choice.None(replaced = false), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.None, away to Answer.None)))
        assertEquals(ServerAddresses.Choice.None(replaced = false), ServerAddresses.choose(listOf(home), emptyMap()))
    }

    /** A local address can be someone else's Shisho on someone else's network, so another server there is only skipped. */
    @Test
    fun anotherServerAtALocalAddressIsSkipped() {
        assertEquals(ServerAddresses.Choice.None(replaced = false), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.Other, away to Answer.None)))
    }

    /**
     * A sync that couldn't reach its address goes again at once when another
     * address took over while it failed, which the check after an unreachable
     * failure can finish before the failure is recorded.
     */
    @Test
    fun aSyncThatFailedGoesAgainAtAnotherAddressInUse() {
        assertTrue(ServerAddresses.syncAgain(failedAt = home, inUse = away))
        assertFalse(ServerAddresses.syncAgain(failedAt = home, inUse = home))
        assertFalse(ServerAddresses.syncAgain(failedAt = home, inUse = null))
        assertTrue(ServerAddresses.syncAgain(failedAt = null, inUse = away))
    }

    /**
     * A stream that failed while playing plays on once another address takes
     * over, as iOS's does, rather than waiting for a tap of Play. One that
     * wasn't playing, or with the same address or none in use, stays.
     */
    @Test
    fun aStreamThatFailedWhilePlayingPlaysOnAtAnotherAddress() {
        assertTrue(ServerAddresses.playAgain(failedPlayingAt = home, inUse = away))
        assertFalse(ServerAddresses.playAgain(failedPlayingAt = home, inUse = home))
        assertFalse(ServerAddresses.playAgain(failedPlayingAt = home, inUse = null))
        assertFalse(ServerAddresses.playAgain(failedPlayingAt = null, inUse = away))
    }

    /**
     * A paused stream loaded from an address no longer in use, as after a
     * switch while it was paused, loads again from the one in use when
     * played, rather than asking the old one for more. With the same address
     * or none in use, or nothing streamed, it plays what it has.
     */
    @Test
    fun aPausedStreamFromAnotherAddressLoadsAgainWhenPlayed() {
        assertTrue(ServerAddresses.loadAgain(loadedFrom = home, inUse = away))
        assertFalse(ServerAddresses.loadAgain(loadedFrom = home, inUse = home))
        assertFalse(ServerAddresses.loadAgain(loadedFrom = home, inUse = null))
        assertFalse(ServerAddresses.loadAgain(loadedFrom = null, inUse = away))
    }

    @Test
    fun anotherServerAtAnInternetAddressWasSetUpAgain() {
        assertEquals(ServerAddresses.Choice.None(replaced = true), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.None, away to Answer.Other)))
        assertEquals(ServerAddresses.Choice.None(replaced = true), ServerAddresses.choose(listOf(away), mapOf(away to Answer.Other)))
    }

    /** While the account's own server answers somewhere, it wasn't set up again. */
    @Test
    fun theServerAnsweringElsewhereIsNotSetUpAgain() {
        assertEquals(ServerAddresses.Choice.Use(home), ServerAddresses.choose(listOf(home, away), mapOf(home to Answer.Same, away to Answer.Other)))
    }

    /** An account with only local addresses keeps the notice it had with one address. */
    @Test
    fun anAccountWithOnlyLocalAddressesStillHearsItWasSetUpAgain() {
        assertEquals(ServerAddresses.Choice.None(replaced = true), ServerAddresses.choose(listOf(home), mapOf(home to Answer.Other)))
        assertEquals(ServerAddresses.Choice.None(replaced = true), ServerAddresses.choose(listOf(home, tailnet), mapOf(home to Answer.None, tailnet to Answer.Other)))
    }

    /** Another server answering at an address is the account's server set up again only where the account's couldn't be someone else's. */
    @Test
    fun anotherServerMeansSetUpAgainOnlyAtAnInternetAddressOrOnAnAllLocalAccount() {
        assertTrue(ServerAddresses.replacedAt(away, listOf(home, away)))
        assertFalse(ServerAddresses.replacedAt(home, listOf(home, away)))
        assertTrue(ServerAddresses.replacedAt(home, listOf(home, tailnet)))
    }

    @Test
    fun theChoiceIsSettledOnceNothingMorePreferredCanAnswer() {
        val both = listOf(home, away)
        assertFalse(ServerAddresses.settled(both, emptyMap()))
        assertFalse(ServerAddresses.settled(both, mapOf(away to Answer.Same)))
        assertTrue(ServerAddresses.settled(both, mapOf(home to Answer.None, away to Answer.Same)))
        assertTrue(ServerAddresses.settled(both, mapOf(home to Answer.Same)))
        assertFalse(ServerAddresses.settled(both, mapOf(home to Answer.None)))
        assertTrue(ServerAddresses.settled(both, mapOf(home to Answer.None, away to Answer.None)))
    }

    /**
     * Once the more preferred addresses have had their wait, any address
     * that answered as the server settles the check: a home address away
     * from home, which can go unanswered until the check's limit, doesn't
     * hold it up. Until one answers, the check keeps waiting.
     */
    @Test
    fun aLessPreferredAnswerSettlesOnceTheMorePreferredHadTheirWait() {
        val both = listOf(home, away)
        assertTrue(ServerAddresses.settled(both, mapOf(away to Answer.Same), waitedForPreferred = true))
        assertFalse(ServerAddresses.settled(both, emptyMap(), waitedForPreferred = true))
        assertFalse(ServerAddresses.settled(both, mapOf(away to Answer.None), waitedForPreferred = true))
        assertFalse(ServerAddresses.settled(both, mapOf(away to Answer.Other), waitedForPreferred = true))
        assertTrue(ServerAddresses.settled(both, mapOf(home to Answer.None, away to Answer.None), waitedForPreferred = true))
    }

    @Test
    fun anAnswerIsTheSameServerByItsInstance() {
        assertEquals(Answer.Same, ServerAddresses.answer("one", account = "one"))
        assertEquals(Answer.Other, ServerAddresses.answer("two", account = "one"))
        assertEquals(Answer.None, ServerAddresses.answer(null, account = "one"))
        assertEquals(Answer.None, ServerAddresses.answer("", account = "one"))
        // An account from before servers had an instance id takes any.
        assertEquals(Answer.Same, ServerAddresses.answer("two", account = ""))
    }

    // Adding and ordering

    @Test
    fun addingAnAddressDependsOnHowItAnswers() {
        assertEquals(ServerAddresses.Adding.Saved, ServerAddresses.adding(Answer.Same))
        assertEquals(ServerAddresses.Adding.Refused, ServerAddresses.adding(Answer.Other))
        assertEquals(ServerAddresses.Adding.SavedUnreachable, ServerAddresses.adding(Answer.None))
    }

    @Test
    fun movingAnAddress() {
        assertEquals(listOf(home, tailnet, away), ServerAddresses.moved(listOf(home, away, tailnet), from = 2, by = -1))
        assertEquals(listOf(away, home, tailnet), ServerAddresses.moved(listOf(home, away, tailnet), from = 0, by = 1))
        assertEquals(listOf(home, away), ServerAddresses.moved(listOf(home, away), from = 0, by = -1))
        assertEquals(listOf(home, away), ServerAddresses.moved(listOf(home, away), from = 1, by = 1))
    }

    // The address shown

    /**
     * A network change stops using a plain HTTP home address until a check
     * finds it answering again, which on the same network it does at once:
     * the Account sheet keeps showing it in use meanwhile, rather than
     * flashing None answering.
     */
    @Test
    fun theAddressShownStaysWhileACheckAfterANetworkChangeRuns() {
        val shown = ShownAddress()
        shown.inUse(home)
        val change = shown.networkChanged(available = true)
        shown.inUse(null)
        assertEquals(home, shown.address)
        shown.checked(change, inUse = home)
        assertEquals(home, shown.address)
    }

    @Test
    fun theAddressShownMovesWhenTheCheckFindsAnother() {
        val shown = ShownAddress()
        shown.inUse(home)
        val change = shown.networkChanged(available = true)
        shown.inUse(null)
        shown.inUse(away)
        assertEquals(away, shown.address)
        shown.checked(change, inUse = away)
        assertEquals(away, shown.address)
    }

    @Test
    fun theAddressShownIsNoneOnceTheCheckFindsNone() {
        val shown = ShownAddress()
        shown.inUse(home)
        val change = shown.networkChanged(available = true)
        shown.inUse(null)
        shown.checked(change, inUse = null)
        assertNull(shown.address)
    }

    /** Only the check after the latest change settles it. */
    @Test
    fun onlyTheLatestNetworkChangesCheckSettlesTheAddressShown() {
        val shown = ShownAddress()
        shown.inUse(home)
        val first = shown.networkChanged(available = true)
        shown.inUse(null)
        val second = shown.networkChanged(available = true)
        shown.checked(first, inUse = null)
        assertEquals(home, shown.address)
        shown.checked(second, inUse = home)
        assertEquals(home, shown.address)
        // Settled: an address dropped now shows at once.
        shown.inUse(null)
        assertNull(shown.address)
    }

    @Test
    fun withNoNetworkNoAddressShows() {
        val shown = ShownAddress()
        shown.inUse(away)
        shown.networkChanged(available = false)
        assertNull(shown.address)
        shown.inUse(null)
        assertNull(shown.address)
    }

    // Naming

    /** In text that wraps, a long name breaks after a dot or before its port, not partway through a word. */
    @Test
    fun aNameInTextBreaksAtItsDotsAndPort() {
        assertEquals("192-168-2-140.\u200Bnip.\u200Bio\u200B:8443", ServerAddresses.wrapping("192-168-2-140.nip.io:8443"))
        assertEquals("nas", ServerAddresses.wrapping("nas"))
    }

    /** An address in a row can break anywhere, so a long one fills its lines rather than leaving its scheme on a line of its own. */
    @Test
    fun anAddressInARowBreaksAnywhere() {
        assertEquals("h\u200Bt\u200Bt\u200Bp\u200B:\u200B/\u200B/\u200Bn\u200Ba\u200Bs", ServerAddresses.breakingAnywhere("http://nas"))
        assertEquals("n", ServerAddresses.breakingAnywhere("n"))
        // Never between a letter and a mark that combines with it.
        assertEquals("e\u0301\u200Ba", ServerAddresses.breakingAnywhere("e\u0301a"))
        assertEquals("", ServerAddresses.breakingAnywhere(""))
    }

    @Test
    fun anAccountIsNamedByItsFirstInternetAddress() {
        assertEquals("books.example.com", ServerAddresses.name(listOf(home, away)))
        assertEquals("192.168.1.20:8080", ServerAddresses.name(listOf(home, tailnet)))
    }

    @Test
    fun thePortShowsWhenItIsNotTheSchemesDefault() {
        assertEquals("books.example.com:8443", ServerAddresses.name(listOf("https://books.example.com:8443")))
        assertEquals("books.example.com", ServerAddresses.name(listOf("https://books.example.com:443")))
        assertEquals("nas", ServerAddresses.name(listOf("http://nas:80")))
        assertEquals("nas:5173", ServerAddresses.name(listOf("http://nas:5173/shisho")))
        assertEquals("[fd00::1]:8080", ServerAddresses.name(listOf("http://[fd00::1]:8080")))
        assertEquals("fd00::1", ServerAddresses.name(listOf("http://[fd00::1]")))
    }
}
