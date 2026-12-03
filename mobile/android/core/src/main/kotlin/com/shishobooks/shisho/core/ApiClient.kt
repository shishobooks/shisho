package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import com.shishobooks.shisho.api.shishoapp.SignInPayload
import com.shishobooks.shisho.api.shishoapp.SignInResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.coroutineContext
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * The one HTTP layer every request of one account goes through. Nothing is
 * cached, so every response the app reads capabilities from came from the
 * server (ADR 0020). The device's trust store, including root certificates
 * the user installed, checks HTTPS (network_security_config.xml).
 */
class ApiClient(
    val baseUrl: String,
    private val credential: String?,
    private val installation: Installation,
    instanceId: String = "",
    /** Called with each capability list a server response carries, from any thread. */
    private val onCapabilities: ((List<String>) -> Unit)? = null,
    /** Called once with the instance an account without one learns. */
    private val onInstance: ((String) -> Unit)? = null,
) {
    /**
     * Whether the server can be reached, which every request reads and
     * updates.
     */
    val reachability = ServerReachability()

    private val lock = Any()

    /**
     * The server instance the account was made on, which every request
     * names so a server set up again refuses to sync it. Empty for an
     * account from before servers had one, until a response says.
     */
    private var instance = instanceId

    // Requests

    suspend fun signIn(username: String, password: String): SignInResponse {
        val payload = SignInPayload(
            username = username, password = password, installationId = installation.id,
            deviceName = installation.deviceName, appVersion = installation.appVersion,
        )
        val body = ShishoJson.encodeToString(SignInPayload.serializer(), payload)
        return try {
            signInResponse(data("mobile/sign-in", method = "POST", body = body))
        } catch (error: ApiError) {
            when {
                error is ApiError.Server && (error.status == 404 || error.status == 405) -> throw ApiError.ServerPredatesApp
                error is ApiError.SignedOut -> throw ApiError.WrongPassword
                else -> throw error
            }
        }
    }

    /**
     * Whether the server answers now, asked quickly: a few seconds at most,
     * so finding the server again never keeps a screen waiting. It's how a
     * server marked unreachable is found again.
     */
    suspend fun checkServer(): Boolean = try {
        data("mobile/server", readsCapabilities = false, timeoutSeconds = 5, check = true)
        true
    } catch (error: CancellationException) {
        throw error
    } catch (error: ApiError) {
        reachability.allowsRequests
    }

    /**
     * Signs the Device out on the server, so its credential stops working.
     * It's best effort: a sign-out offline still forgets the credential. It's
     * tried whatever was last heard of the server, which may be out of date,
     * since a credential left valid on a server that's back is worse than a
     * request that fails.
     */
    suspend fun signOut() {
        try {
            data("mobile/device", method = "DELETE", check = true)
        } catch (_: ApiError) {
        }
    }

    /**
     * One page of the feed, and what the user can access now, when the
     * server says (ADR 0023).
     */
    data class FeedPage(val response: FeedResponse, val access: FeedAccess?)

    /**
     * The changes after cursor. expiredThrough is the last page's, so the
     * server can tell a cursor that missed expired deletions from one that
     * was downloading from the start when they expired. withoutPages leaves
     * CBZs' pages out, for a server listing `page_lists`.
     */
    suspend fun changes(cursor: Long, expiredThrough: Long, limit: Int = 500, withoutPages: Boolean = false): FeedPage {
        val query = buildList {
            add("cursor" to cursor.toString())
            add("expired_through" to expiredThrough.toString())
            add("limit" to limit.toString())
            if (withoutPages) add("without_pages" to "true")
        }
        return feed(data("mobile/changes", query = query))
    }

    /**
     * One page of a Library's or List's whole fetch, for one the user just
     * gained access to.
     */
    suspend fun scopedChanges(
        libraryId: Long? = null, listId: Long? = null, cursor: Long, limit: Int = 500, withoutPages: Boolean = false,
    ): FeedPage {
        val query = buildList {
            add("cursor" to cursor.toString())
            add("limit" to limit.toString())
            if (withoutPages) add("without_pages" to "true")
            libraryId?.let { add("library_id" to it.toString()) }
            listId?.let { add("list_id" to it.toString()) }
        }
        return feed(data("mobile/changes", query = query))
    }

    private suspend fun feed(body: ByteArray): FeedPage = withContext(Dispatchers.Default) {
        FeedPage(feedPage(body), feedAccess(body))
    }

    /**
     * A Book's cover at size pixels, keyed by its cover version so the
     * server sends it as immutable.
     */
    suspend fun cover(bookId: Long, version: String, size: Int, renderKey: String): ByteArray =
        data("mobile/books/$bookId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false)

    /** A File's own cover at size pixels, keyed by its cover version. */
    suspend fun fileCover(fileId: Long, version: String, size: Int, renderKey: String): ByteArray =
        data("mobile/files/$fileId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false)

    private fun coverQuery(version: String, size: Int, renderKey: String) =
        listOf("v" to version, "size" to size.toString(), "r" to renderKey)

    // Plumbing

    private fun request(path: String, method: String, query: List<Pair<String, String>>, body: String?): Request {
        val url = baseUrl.toHttpUrl().newBuilder().addPathSegments(path)
        for ((name, value) in query) url.addQueryParameter(name, value)
        val request = Request.Builder().url(url.build())
            .method(method, body?.toRequestBody(JSON_TYPE))
            .header("Accept", "application/json")
            .header("X-Shisho-App-Protocol", Installation.APP_PROTOCOL.toString())
            // For the server's access log.
            .header("X-Shisho-App-Version", installation.appVersion)
            // For the Device list, which names the app's platform.
            .header("X-Shisho-App-Platform", Installation.PLATFORM)
        credential?.let { request.header("Authorization", "Bearer $it") }
        val instance = synchronized(lock) { instance }
        if (instance.isNotEmpty()) request.header("X-Shisho-Instance", instance)
        return request.build()
    }

    private suspend fun data(
        path: String, method: String = "GET", query: List<Pair<String, String>> = emptyList(), body: String? = null,
        readsCapabilities: Boolean = true, timeoutSeconds: Long? = null, check: Boolean = false,
    ): ByteArray {
        // Known not to answer: fail at once rather than wait out a timeout.
        // A check is how it's found again.
        if (!check && !reachability.allowsRequests) throw ApiError.Unreachable("offline")
        val request = request(path, method, query, body)
        // Plain HTTP goes to the local network only, whatever asked for it.
        if (!request.url.isHttps && !ServerAddress.isLocal(request.url.host)) {
            throw ApiError.Unreachable("plain HTTP to ${request.url.host}")
        }
        val call = http.newCall(request)
        if (timeoutSeconds != null) call.timeout().timeout(timeoutSeconds, TimeUnit.SECONDS)
        val response = try {
            call.answer()
        } catch (error: IOException) {
            coroutineContext.ensureActive()
            reachability.failed(error)
            throw transportError(error)
        }
        reachability.answered()
        if (readsCapabilities) {
            response.headers["X-Shisho-Capabilities"]?.let { listed ->
                onCapabilities?.invoke(listed.split(",").map { it.trim() }.filter { it.isNotEmpty() })
            }
        }
        response.headers["X-Shisho-Instance"]?.takeIf { it.isNotEmpty() }?.let { served ->
            // The server refuses a request naming another instance, but
            // something in front of it may drop the header, so an answer from
            // another instance is refused here too, before anything reads it.
            val adopted = synchronized(lock) {
                when {
                    instance.isNotEmpty() && instance != served -> throw ApiError.ServerReplaced
                    // Only an answer that took the credential is from the
                    // account's server: one set up again refuses it.
                    instance.isEmpty() && response.ok -> {
                        instance = served
                        true
                    }
                    else -> false
                }
            }
            if (adopted) onInstance?.invoke(served)
        }
        if (response.ok) return response.body
        throw errorFor(response.status, response.headers, response.body)
    }

    /** A whole answer, read off the main thread. */
    private class Answer(val status: Int, val headers: Map<String, String?>, val body: ByteArray) {
        val ok get() = status in 200..299
    }

    private suspend fun Call.answer(): Answer = suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { cancel() }
        enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) {
                if (continuation.isActive) continuation.resumeWithException(e)
            }

            override fun onResponse(call: Call, response: Response) {
                try {
                    val body = response.use { it.body.bytes() }
                    if (continuation.isActive) continuation.resume(Answer(response.code, HEADERS.associateWith { response.header(it) }, body))
                } catch (error: IOException) {
                    if (continuation.isActive) continuation.resumeWithException(error)
                }
            }
        })
    }

    @Serializable
    private data class ErrorBody(val error: Inner? = null) {
        @Serializable
        data class Inner(val code: String? = null, val message: String? = null)
    }

    // The API types decode leniently (ADR 0020), so any JSON decodes as one,
    // with every field at its zero value. A response that changes what's on
    // the device must have the fields only Shisho sends: an empty page from
    // something else would end a download from the start and drop every Book
    // it hadn't reached.

    @Serializable
    private data class FeedShape(
        val cursor: Long,
        val entries: List<JsonElement>,
        @SerialName("has_more") val hasMore: Boolean,
        @SerialName("start_over") val startOver: Boolean,
    )

    @Serializable
    private data class AccessShape(val access: Access) {
        @Serializable
        data class Access(
            @SerialName("library_ids") val libraryIds: List<Long>,
            @SerialName("list_ids") val listIds: List<Long>,
        )
    }

    companion object {
        private val JSON_TYPE = "application/json".toMediaType()

        /** The response headers the app reads. */
        private val HEADERS = listOf("X-Shisho-Capabilities", "X-Shisho-Instance", "X-Shisho-Server-Version", "Location")

        /** Strict about what's required, unlike [ShishoJson]. */
        private val strict = Json { ignoreUnknownKeys = true }

        /** Every account's requests share its connections. */
        private val http = OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .addInterceptor(RedirectPolicy)
            .connectTimeout(30, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .writeTimeout(30, TimeUnit.SECONDS)
            .build()

        /**
         * A feed page, which always has its cursor, entries, and paging
         * flags. A server from before the app answers with the web app's
         * page, which isn't JSON.
         */
        fun feedPage(body: ByteArray): FeedResponse = parse {
            val text = body.decodeToString()
            strict.decodeFromString(FeedShape.serializer(), text)
            ShishoJson.decodeFromString(FeedResponse.serializer(), text)
        } ?: throw ApiError.ServerPredatesApp

        /**
         * What a feed page says the user can access, or null when it doesn't
         * say. A page decodes leniently, so without this a server from before
         * access was sent would read as access to nothing, and the app would
         * drop every Library.
         */
        fun feedAccess(body: ByteArray): FeedAccess? = parse {
            val text = body.decodeToString()
            strict.decodeFromString(AccessShape.serializer(), text)
            ShishoJson.decodeFromString(FeedResponse.serializer(), text).access
        }

        /** A sign-in, which always names its credential, Device, and user. */
        fun signInResponse(body: ByteArray): SignInResponse {
            val response = parse { ShishoJson.decodeFromString(SignInResponse.serializer(), body.decodeToString()) }
            if (response == null || response.credential.isEmpty() || response.deviceId.isEmpty() || response.user.id <= 0) {
                throw ApiError.ServerPredatesApp
            }
            return response
        }

        /** Why a request never got a response. */
        fun transportError(error: IOException): ApiError =
            if (ConnectionRules.isUntrusted(error)) ApiError.UntrustedCertificate else ApiError.Unreachable(error.message ?: error.javaClass.simpleName)

        fun errorFor(status: Int, headers: Map<String, String?>, body: ByteArray): ApiError {
            val parsed = parse { strict.decodeFromString(ErrorBody.serializer(), body.decodeToString()) }?.error
            val code = parsed?.code ?: ""
            val serverVersion = headers["X-Shisho-Server-Version"]?.takeIf { it.isNotEmpty() }
            // Shisho answers every refusal with its error body, and every 401
            // with the code unauthorized. A 401 or 403 that isn't Shisho's came
            // from something in front of it, and must not sign the device out.
            if ((status == 401 && code != "unauthorized") || (status == 403 && code.isEmpty())) return ApiError.BlockedByProxy
            // A redirect RedirectPolicy refused to follow, to another server.
            // Its address is the part before the app's paths, as the address
            // field takes it.
            if (status in 300..399) return ApiError.Redirected((headers["Location"] ?: "").substringBefore("/mobile/"))
            return when {
                status == 403 && code == "demo_mode" -> ApiError.DemoMode
                status == 409 && code == "server_replaced" -> ApiError.ServerReplaced
                status == 426 && code == "server_update_required" -> ApiError.ServerTooOld(serverVersion)
                status == 426 -> ApiError.AppTooOld(serverVersion)
                status == 403 && code == "password_reset_required" -> ApiError.PasswordResetRequired
                status == 403 -> ApiError.NoAccess
                status == 401 -> ApiError.SignedOut
                else -> ApiError.Server(status, parsed?.message ?: "HTTP $status")
            }
        }

        private fun <T> parse(decode: () -> T): T? = try {
            decode()
        } catch (_: IllegalArgumentException) {
            // SerializationException is one.
            null
        }
    }
}
