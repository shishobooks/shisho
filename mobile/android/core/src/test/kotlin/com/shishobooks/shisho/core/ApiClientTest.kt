package com.shishobooks.shisho.core

import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import java.net.ConnectException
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
}
