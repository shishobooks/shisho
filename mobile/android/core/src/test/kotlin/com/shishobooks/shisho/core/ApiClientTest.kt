package com.shishobooks.shisho.core

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import java.io.File
import java.net.ConnectException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlin.time.measureTime

internal val testInstallation = Installation(id = "install-1", appVersion = "0.1.0 (1)", deviceName = "Pixel")

class ApiClientTest {
    private val server = MockWebServer()

    @BeforeTest
    fun start() = server.start()

    @AfterTest
    fun stop() = server.close()

    private val address get() = server.url("/").toString().trimEnd('/')

    private fun client(instance: String = "", onInstance: (String) -> Unit = {}, onCapabilities: (List<String>) -> Unit = {}) =
        ApiClient(address, credential = "c", installation = testInstallation, instanceId = instance, onCapabilities = onCapabilities, onInstance = onInstance)

    private fun page(instance: String = "") = MockResponse.Builder()
        .addHeader("X-Shisho-Instance", instance)
        .addHeader("X-Shisho-Capabilities", "journal,page_lists")
        .body("""{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}""").build()

    @Test
    fun everyRequestSaysWhosAsking() = runTest {
        server.enqueue(page("one"))
        var listed = emptyList<String>()
        client("one", onCapabilities = { listed = it }).changes(cursor = 4, expiredThrough = 2)
        val request = server.takeRequest()
        assertEquals("1", request.headers["X-Shisho-App-Protocol"])
        assertEquals("0.1.0 (1)", request.headers["X-Shisho-App-Version"])
        assertEquals("android", request.headers["X-Shisho-App-Platform"])
        assertEquals("Bearer c", request.headers["Authorization"])
        assertEquals("one", request.headers["X-Shisho-Instance"])
        assertEquals("/mobile/changes?cursor=4&expired_through=2&limit=500", request.target)
        assertEquals(listOf("journal", "page_lists"), listed)
    }

    /**
     * Every request names the protocol the account speaks to its server,
     * and a capability list means what it does under the protocol its
     * request named: protocol 2's baseline folds in protocol 1's
     * capabilities (ADR 0037).
     */
    @Test
    fun requestsNameTheProtocolTheAccountSpeaks() = runTest {
        var listed = emptyList<String>()
        val client = client("one", onCapabilities = { listed = it })
        assertEquals(AppProtocol.FIRST, client.speaks)
        client.speak(2)
        server.enqueue(MockResponse.Builder().addHeader("X-Shisho-Capabilities", "stats").body("""{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}""").build())
        client.changes(cursor = 0, expiredThrough = 0)
        assertEquals("2", server.takeRequest().headers["X-Shisho-App-Protocol"])
        assertEquals(listOf("page_lists", "journal_outcomes", "stats"), listed)
        assertEquals("2", client.identity()["X-Shisho-App-Protocol"], "the player's requests too")
    }

    /** An answer to a request sent under protocol 1 lists its capabilities under 1, though the account moved to 2 meanwhile. */
    @Test
    fun capabilitiesAreReadUnderTheProtocolTheirRequestNamed() = runTest {
        val asked = CountDownLatch(1)
        val answer = CountDownLatch(1)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                asked.countDown()
                answer.await(5, TimeUnit.SECONDS)
                return MockResponse.Builder().addHeader("X-Shisho-Capabilities", "stats")
                    .body("""{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}""").build()
            }
        }
        var listed = emptyList<String>()
        val client = client("one", onCapabilities = { listed = it })
        val pending = async(Dispatchers.IO) { client.changes(cursor = 0, expiredThrough = 0) }
        assertTrue(asked.await(5, TimeUnit.SECONDS))
        client.speak(2)
        answer.countDown()
        pending.await()
        assertEquals(listOf("stats"), listed, "read under protocol 1, whose baseline folds in nothing")
    }

    /** The server says which protocols it accepts without a sign-in. */
    @Test
    fun theServerSaysWhichProtocolsItAccepts() = runTest {
        server.enqueue(MockResponse.Builder().body("""{"protocol_min":1,"protocol_max":2,"instance_id":"one"}""").build())
        val info = client("one").serverInfo()
        assertEquals(1L to 2L, info.protocolMin to info.protocolMax)
        assertEquals("/mobile/server", server.takeRequest().target)
        server.enqueue(MockResponse.Builder().body("""{"instance_id":"one"}""").build())
        assertFailsWith<ApiError.ServerPredatesApp> { client("one").serverInfo() }
    }

    /** One of an audiobook File's Tracks downloads at its own route, saying what the server served it as. */
    @Test
    fun aDownloadCopiesAtItsOwnRoute() = runTest {
        server.enqueue(MockResponse.Builder().addHeader("Content-Type", "audio/mpeg").body("abc").build())
        val into = File(TempFiles.folder("tracks"), "track.part")
        val fetched = client().downloadTrack(10, 101, into)
        assertEquals("/mobile/files/10/tracks/101/download", server.takeRequest().target)
        assertEquals(3L, fetched.bytes)
        assertEquals("audio/mpeg", fetched.contentType)
        assertEquals("$address/mobile/files/10/tracks/101/stream", client().trackUrl(10, 101, "stream"))
    }

    @Test
    fun aServerUnderAPathKeepsIt() = runTest {
        server.enqueue(page())
        ApiClient("$address/shisho", "c", testInstallation).changes(0, 0)
        assertTrue(server.takeRequest().target.startsWith("/shisho/mobile/changes?"))
    }

    /**
     * An account from before servers had an instance id names none until a
     * response says which it is, then keeps that one.
     */
    @Test
    fun anAccountWithoutAnInstanceAdoptsTheFirstItSees() = runTest {
        server.enqueue(page("one"))
        server.enqueue(page("one"))
        val adopted = mutableListOf<String>()
        val client = client(onInstance = { adopted += it })
        client.changes(0, 0)
        client.changes(0, 0)
        assertNull(server.takeRequest().headers["X-Shisho-Instance"])
        assertEquals("one", server.takeRequest().headers["X-Shisho-Instance"])
        assertEquals(listOf("one"), adopted)
    }

    /**
     * A server that refuses the credential may be another server, set up
     * again, so its instance isn't the account's.
     */
    @Test
    fun aRefusedCredentialTeachesNoInstance() = runTest {
        server.enqueue(MockResponse.Builder().code(401).addHeader("X-Shisho-Instance", "fresh").body("""{"error":{"code":"unauthorized","message":"m"}}""").build())
        server.enqueue(page("fresh"))
        val client = client()
        assertFailsWith<ApiError.SignedOut> { client.changes(0, 0) }
        client.changes(0, 0)
        server.takeRequest()
        assertNull(server.takeRequest().headers["X-Shisho-Instance"])
    }

    /**
     * Something in front of the server may drop the instance the app names,
     * so an answer from another instance is refused here too, before the feed
     * is applied.
     */
    @Test
    fun anAnswerFromAnotherInstanceIsAReplacedServer() = runTest {
        server.enqueue(page("two"))
        assertFailsWith<ApiError.ServerReplaced> { client("one").changes(0, 0) }
    }

    @Test
    fun signingInSendsTheInstallation() = runTest {
        server.enqueue(MockResponse.Builder().body("""{"credential":"abc","device_id":"d","user":{"id":1,"username":"u"},"server":{"instance_id":"i"}}""").build())
        val signedIn = ApiClient(address, null, testInstallation).signIn("u", "p")
        assertEquals("i", signedIn.server.instanceId)
        val sent = server.takeRequest().body!!.utf8()
        assertTrue(sent.contains(""""installation_id":"install-1""""), sent)
        assertTrue(sent.contains(""""device_name":"Pixel""""), sent)
    }

    @Test
    fun signingInExplainsTheServersAnswers() = runTest {
        val client = ApiClient(address, null, testInstallation)
        server.enqueue(MockResponse.Builder().code(405).build())
        assertFailsWith<ApiError.ServerPredatesApp> { client.signIn("u", "p") }
        server.enqueue(MockResponse.Builder().code(401).body("""{"error":{"code":"unauthorized","message":"m"}}""").build())
        assertFailsWith<ApiError.WrongPassword> { client.signIn("u", "p") }
    }

    @Test
    fun aRedirectElsewhereIsRefused() = runTest {
        server.enqueue(MockResponse.Builder().code(302).addHeader("Location", "https://evil.example.net/mobile/changes").build())
        assertEquals("https://evil.example.net", assertFailsWith<ApiError.Redirected> { client().changes(0, 0) }.server)
        assertEquals(1, server.requestCount)
    }

    /**
     * Signing out tells the server even while the last word was that it
     * can't be reached, which may be out of date: otherwise the Device's
     * credential would stay valid on a server that's back.
     */
    @Test
    fun signingOutTriesTheServerWhateverWasLastHeard() = runTest {
        server.enqueue(MockResponse.Builder().code(204).build())
        val client = client()
        client.reachability.failed(ConnectException())
        client.signOut()
        val request = server.takeRequest()
        assertEquals("DELETE /mobile/device", "${request.method} ${request.target}")
    }

    /** A client known not to reach its server fails at once rather than waiting out a timeout. */
    @Test
    fun requestsFailAtOnceWhileTheServerCantBeReached() = runTest {
        val client = ApiClient("https://shisho.invalid", "c", testInstallation)
        client.reachability.networkChanged(available = false)
        val took = measureTime {
            assertFailsWith<ApiError.Unreachable> { client.fileCover(1, "1", 128, "") }
        }
        assertTrue(took < 1.seconds)
    }

    @Test
    fun aServerThatDoesntAnswerIsUnreachableUntilItDoes() = runTest {
        server.close()
        val client = client()
        assertFailsWith<ApiError.Unreachable> { client.changes(0, 0) }
        assertEquals(Connection.Unreachable, client.reachability.connection)
        assertTrue(!client.checkServer())
    }

    @Test
    fun plainHttpNeverLeavesTheLocalNetwork() = runTest {
        assertFailsWith<ApiError.Unreachable> { ApiClient("http://shisho.example.com", "c", testInstallation).changes(0, 0) }
    }

    // Server Addresses

    private fun serverInfo(instance: String) = MockResponse.Builder().body("""{"protocol_min":1,"protocol_max":1,"instance_id":"$instance"}""").build()

    /** An address no server listens at, which refuses a connection at once. */
    private fun deadAddress(): String {
        val dead = MockWebServer()
        dead.start()
        val address = dead.url("/").toString().trimEnd('/')
        dead.close()
        return address
    }

    /** A check asks who's there with nothing that names the account: no credential, and no instance. */
    @Test
    fun aCheckCarriesNoCredential() = runTest {
        server.enqueue(serverInfo("one"))
        val probe = client("one").probe(address)
        assertEquals(ApiClient.Probe.Answered("one"), probe)
        val request = server.takeRequest()
        assertEquals("/mobile/server", request.target)
        assertNull(request.headers["Authorization"])
        assertNull(request.headers["X-Shisho-Instance"])
        assertEquals("1", request.headers["X-Shisho-App-Protocol"])
    }

    /**
     * The credential goes only to an address that has answered as the
     * account's server: another server at the first address hears only the
     * check, and the request goes to the next.
     */
    @Test
    fun noCredentialGoesToAnAddressBeforeItAnswersAsTheServer() = runTest {
        MockWebServer().use { other ->
            other.start()
            other.enqueue(serverInfo("two"))
            server.enqueue(serverInfo("one"))
            server.enqueue(page("one"))
            val client = ApiClient(
                listOf(other.url("/").toString().trimEnd('/'), address), "c", testInstallation, "one",
            )
            client.changes(0, 0)
            assertEquals(1, other.requestCount)
            val checked = other.takeRequest()
            assertEquals("/mobile/server", checked.target)
            assertNull(checked.headers["Authorization"])
            val probe = server.takeRequest()
            assertEquals("/mobile/server", probe.target)
            assertNull(probe.headers["Authorization"])
            val synced = server.takeRequest()
            assertTrue(synced.target.startsWith("/mobile/changes"))
            assertEquals("Bearer c", synced.headers["Authorization"])
            assertEquals(address, client.addressInUse)
        }
    }

    @Test
    fun aLessPreferredAddressIsUsedWhenTheFirstDoesntAnswer() = runTest {
        server.enqueue(serverInfo("one"))
        server.enqueue(page("one"))
        val heard = mutableListOf<String?>()
        val client = ApiClient(listOf(deadAddress(), address), "c", testInstallation, "one")
        client.observeAddress { heard += it }
        assertTrue(client.checkServer())
        assertEquals(address, client.addressInUse)
        assertEquals(listOf<String?>(address), heard)
        client.changes(0, 0)
        assertEquals(Connection.Online, client.reachability.connection)
    }

    /** With no address answering as the account's server, nothing carrying the credential is sent anywhere. */
    @Test
    fun noAddressAnsweringSendsNoCredential() = runTest {
        server.enqueue(serverInfo("two"))
        var replaced = 0
        val client = ApiClient(listOf(address), "c", testInstallation, "one", onServerReplaced = { replaced++ })
        assertFailsWith<ApiError> { client.changes(0, 0) }
        assertEquals(1, server.requestCount)
        assertNull(server.takeRequest().headers["Authorization"])
        assertNull(client.addressInUse)
        // The only address is local, as an account with one home address
        // has always been told its server was set up again.
        assertEquals(1, replaced)
    }

    /**
     * A local address that answered on one network can be someone else's
     * server on the next, so after a network change the credential waits
     * for it to answer again.
     */
    @Test
    fun aLocalAddressAnswersAgainAfterTheNetworkChanges() = runTest {
        server.enqueue(serverInfo("one"))
        server.enqueue(serverInfo("one"))
        server.enqueue(page("one"))
        val client = ApiClient(listOf(address), "c", testInstallation, "one")
        assertTrue(client.checkServer())
        client.networkChanged()
        assertNull(client.addressInUse)
        client.changes(0, 0)
        assertEquals("/mobile/server", server.takeRequest().target)
        val again = server.takeRequest()
        assertEquals("/mobile/server", again.target)
        assertNull(again.headers["Authorization"])
        assertTrue(server.takeRequest().target.startsWith("/mobile/changes"))
    }

    /**
     * A server that answers slowly is still used while no other address
     * answers, rather than taken for none, as on a slow connection or a
     * busy phone.
     */
    @Test
    fun aSlowServerIsUsedWhileNoOtherAddressAnswers() = runTest {
        server.enqueue(MockResponse.Builder().headersDelay(3, TimeUnit.SECONDS).body("""{"protocol_min":1,"protocol_max":1,"instance_id":"one"}""").build())
        val client = ApiClient(listOf(deadAddress(), address), "c", testInstallation, "one")
        assertTrue(withContext(Dispatchers.IO) { client.checkServer() })
        assertEquals(address, client.addressInUse)
    }

    /** A more preferred address that answers within its wait is used, though a less preferred one answered first. */
    @Test
    fun aPreferredAddressThatAnswersWithinItsWaitIsUsed() = runTest {
        MockWebServer().use { home ->
            home.start()
            home.enqueue(MockResponse.Builder().headersDelay(1, TimeUnit.SECONDS).body("""{"protocol_min":1,"protocol_max":1,"instance_id":"one"}""").build())
            server.enqueue(serverInfo("one"))
            val homeAddress = home.url("/").toString().trimEnd('/')
            val client = ApiClient(listOf(homeAddress, address), "c", testInstallation, "one")
            assertTrue(withContext(Dispatchers.IO) { client.checkServer() })
            assertEquals(homeAddress, client.addressInUse)
        }
    }

    /**
     * A more preferred address that never answers, as a home address away
     * from home, holds the check up only briefly once another answers.
     */
    @Test
    fun aPreferredAddressThatDoesntAnswerHoldsTheCheckUpBriefly() = runTest {
        MockWebServer().use { home ->
            home.start()
            home.enqueue(MockResponse.Builder().headersDelay(10, TimeUnit.SECONDS).body("""{"protocol_min":1,"protocol_max":1,"instance_id":"one"}""").build())
            server.enqueue(serverInfo("one"))
            val client = ApiClient(listOf(home.url("/").toString().trimEnd('/'), address), "c", testInstallation, "one")
            val took = measureTime { withContext(Dispatchers.IO) { client.checkServer() } }
            assertEquals(address, client.addressInUse)
            // Well short of the 5 seconds each address gets.
            assertTrue(took < 4.seconds, "took $took")
        }
    }

    /** A File's address for the player follows the address in use, and there is none before one answers. */
    @Test
    fun aFilesAddressFollowsTheAddressInUse() = runTest {
        server.enqueue(serverInfo("one"))
        val client = ApiClient(listOf(deadAddress(), address), "c", testInstallation, "one")
        assertNull(client.fileUrl(3, "stream"))
        client.checkServer()
        assertEquals("$address/mobile/files/3/stream", client.fileUrl(3, "stream"))
    }

    /**
     * A check asks before the credential goes, so whatever is at an address
     * answers it, and a refusal from there can't end the account's sign-in:
     * it says only that something is in the way, as a proxy's does.
     */
    @Test
    fun aRefusalOfACheckNeverEndsTheSignIn() = runTest {
        server.enqueue(MockResponse.Builder().code(401).body("""{"error":{"code":"unauthorized","message":"no"}}""").build())
        val client = ApiClient(listOf(address, deadAddress()), "c", testInstallation, "one")
        assertFailsWith<ApiError.BlockedByProxy> { client.changes(0, 0) }
        assertEquals(Connection.Online, client.reachability.connection)
    }

    /**
     * A check made on the network before a change can't pick the address:
     * what answered there may be someone else's server on this one, so it's
     * asked again.
     */
    @Test
    fun aCheckFromTheNetworkBeforeDecidesNothing() = runTest {
        server.enqueue(MockResponse.Builder().headersDelay(500, TimeUnit.MILLISECONDS).body("""{"protocol_min":1,"protocol_max":1,"instance_id":"one"}""").build())
        server.enqueue(serverInfo("one"))
        val client = ApiClient(listOf(address), "c", testInstallation, "one")
        val check = async(Dispatchers.IO) { client.checkServer() }
        Thread.sleep(200)
        client.networkChanged()
        assertTrue(check.await())
        assertEquals(2, server.requestCount)
    }

    /** With no network, no address answers, HTTPS or not. */
    @Test
    fun noAddressIsInUseWithoutANetwork() {
        val client = ApiClient("https://books.example.com", "c", testInstallation)
        client.networkChanged()
        assertEquals("https://books.example.com", client.addressInUse)
        client.networkChanged(available = false)
        assertNull(client.addressInUse)
    }
}
