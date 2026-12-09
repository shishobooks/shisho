package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import com.shishobooks.shisho.api.shishoapp.JournalPayload
import com.shishobooks.shisho.api.shishoapp.JournalResponse
import com.shishobooks.shisho.api.shishoapp.PageList
import com.shishobooks.shisho.api.shishoapp.SignInPayload
import com.shishobooks.shisho.api.shishoapp.SignInResponse
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDay
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.URLDecoder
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
     * Sends a batch of the journal (ADR 0024). The answer has a result for
     * every event, in order; one without, from something other than Shisho,
     * fails, so the batch is kept to send again. A batch none of which
     * reached the server fails with [RequestNotSent].
     */
    suspend fun journal(rows: List<JournalRow>, clock: Double = nowSeconds()): JournalResponse {
        val events = rows.map { row ->
            buildJsonObject {
                put("id", JsonPrimitive(row.eventId))
                put("type", JsonPrimitive(row.type))
                put("at", JsonPrimitive(JournalTime.string(row.at)))
                put("payload", ShishoJson.parseToJsonElement(row.wirePayload ?: row.payload))
            }
        }
        val body = ShishoJson.encodeToString(JournalPayload.serializer(), JournalPayload(clock = JournalTime.string(clock), events = events))
        return journalResponse(data("mobile/journal", method = "POST", body = body, flagsUnsent = true), rows.size)
    }

    /**
     * The user's Reading Stats for year, or all time with null. A response
     * without its time zone and totals, from something other than Shisho, is
     * an error, so the copy on the device stays.
     */
    suspend fun stats(year: Long?): StatsResponse =
        statsResponse(data("mobile/stats", query = listOfNotNull(year?.let { "year" to it.toString() })))

    /**
     * The user's reading a day at a time for year, or the last 12 months
     * with null, for Reading Stats' Calendar.
     */
    suspend fun statsHeatmap(year: Int?): StatsHeatmapResponse =
        statsHeatmapResponse(data("mobile/stats/heatmap", query = listOfNotNull(year?.let { "year" to it.toString() })))

    /** One month, 1 to 12, of the user's Reading Stats calendar. */
    suspend fun statsCalendar(year: Int, month: Int): StatsCalendarResponse =
        statsCalendarResponse(data("mobile/stats/calendar", query = listOf("year" to year.toString(), "month" to month.toString())))

    /** One day's Reading Sessions and finishes, day as YYYY-MM-DD. */
    suspend fun statsDay(day: String): StatsDayResponse = statsDayResponse(data("mobile/stats/day", query = listOf("day" to day)))

    /** A File fetched to the device: how many bytes it has, and the name the server gave it. */
    data class Fetched(val bytes: Long, val filename: String?)

    /**
     * Downloads a File as it is into into, carrying on from what's there
     * already when the server can (Range), and starting over when it can't.
     * progress hears how far it has got, from 0 to 1, or null before the
     * size is known.
     */
    suspend fun download(fileId: Long, into: File, progress: (Double?) -> Unit = {}): Fetched =
        transfer("mobile/files/$fileId/download", into, resume = true, timeoutSeconds = null, progress = progress)

    /**
     * The File as the server generates it to share, with Shisho's current
     * metadata. The server builds it before answering, which can take a
     * while for a large File the first time.
     */
    suspend fun share(fileId: Long, into: File, progress: (Double?) -> Unit = {}): Fetched =
        transfer("mobile/files/$fileId/share", into, resume = false, timeoutSeconds = SHARE_TIMEOUT_SECONDS, progress = progress)

    private suspend fun transfer(path: String, into: File, resume: Boolean, timeoutSeconds: Long?, progress: (Double?) -> Unit): Fetched =
        withContext(Dispatchers.IO) {
            if (!reachability.allowsRequests) throw ApiError.Unreachable("offline")
            // Names the copy of the File what's there came from, so carrying
            // on never appends a replaced File to the old one's start.
            val validator = validatorFile(into)
            // Without the name of the copy it came from, what's there can't
            // be told from another copy's start, so it starts over.
            var from = if (resume && into.exists() && validator.exists()) into.length() else 0L
            if (from == 0L) into.delete()
            // The server builds a shared File before answering, which can
            // outlast the usual wait for a read.
            val http = if (timeoutSeconds != null) http.newBuilder().readTimeout(timeoutSeconds, TimeUnit.SECONDS).build() else http
            repeat(2) {
                val base = request(path, "GET", emptyList(), null)
                if (!base.url.isHttps && !ServerAddress.isLocal(base.url.host)) throw ApiError.Unreachable("plain HTTP to ${base.url.host}")
                val copy = if (from > 0 && validator.exists()) validator.readText() else null
                val request = base.newBuilder().header("Accept", "*/*").apply {
                    if (from > 0) header("Range", "bytes=$from-")
                    if (copy != null) header("If-Range", copy)
                }.build()
                val call = http.newCall(request)
                val fetched = coroutineScope<Fetched?> {
                    // A transfer that's stopped stops reading at once, so
                    // nothing else writes to its file meanwhile.
                    val stopping = launch(start = CoroutineStart.UNDISPATCHED) {
                        try {
                            awaitCancellation()
                        } finally {
                            call.cancel()
                        }
                    }
                    try {
                        val response = try {
                            call.execute()
                        } catch (error: IOException) {
                            ensureActive()
                            reachability.failed(error)
                            throw transportError(error)
                        }
                        reachability.answered()
                        response.use {
                            val served = response.header("X-Shisho-Instance")
                            val instance = synchronized(lock) { instance }
                            if (!served.isNullOrEmpty() && instance.isNotEmpty() && served != instance) throw ApiError.ServerReplaced
                            // A part that doesn't start where what's there
                            // ends can't be appended to it.
                            val followsOn = response.code != 206 || rangeStart(response.header("Content-Range")) == from
                            when {
                                // What's there is the whole File already, or not
                                // a part of this one: start over.
                                (response.code == 416 && from > 0) || !followsOn -> {
                                    into.delete()
                                    from = 0
                                    return@coroutineScope null
                                }
                                !response.isSuccessful -> throw errorFor(response.code, HEADERS.associateWith { response.header(it) }, response.body.bytes())
                            }
                            val appending = response.code == 206 && from > 0
                            if (!appending) from = 0
                            // A new copy's name goes only once the old copy's
                            // bytes are gone, so a stop between the two never
                            // pairs them.
                            if (!appending) validator.delete()
                            val named = response.header("ETag")?.takeUnless { it.startsWith("W/") } ?: response.header("Last-Modified")
                            val length = response.body.contentLength().takeIf { it >= 0 }
                            // A part names the whole File's size, which a part
                            // short of its end doesn't reach.
                            val total = (if (response.code == 206) rangeTotal(response.header("Content-Range")) else null) ?: length?.let { it + from }
                            var got = from
                            progress(total?.let { got.toDouble() / it })
                            try {
                                FileOutputStream(into, appending).use { out ->
                                    if (resume && !appending && named != null) validator.writeText(named)
                                    response.body.source().use { source ->
                                        val buffer = ByteArray(BUFFER)
                                        var reported = got
                                        while (true) {
                                            val read = source.read(buffer)
                                            if (read < 0) break
                                            out.write(buffer, 0, read)
                                            got += read
                                            if (total != null && got - reported >= total / 200 + 1) {
                                                reported = got
                                                progress(got.toDouble() / total)
                                            }
                                        }
                                    }
                                }
                            } catch (error: IOException) {
                                ensureActive()
                                reachability.failed(error)
                                throw transportError(error)
                            }
                            if (total != null && got != total) throw ApiError.Unreachable("ended after $got of $total bytes")
                            validator.delete()
                            progress(1.0)
                            Fetched(got, filename(response.header("Content-Disposition")))
                        }
                    } finally {
                        stopping.cancel()
                    }
                }
                if (fetched != null) return@withContext fetched
            }
            throw ApiError.Server(416, "HTTP 416")
        }

    /**
     * A File's address on the server for the player or a Download: its bytes
     * as they are ("download"), for playing ("stream"), or as the server
     * generates it to share ("share"). Requests to it carry [identity].
     */
    fun fileUrl(fileId: Long, kind: String): String = baseUrl.toHttpUrl().newBuilder().addPathSegments("mobile/files/$fileId/$kind").build().toString()

    /**
     * The headers every request names the app and the account with, for
     * requests made outside this class, such as the player's.
     */
    fun identity(): Map<String, String> = request("mobile/server", "GET", emptyList(), null).headers.toMap() - "Accept"

    /**
     * Whether a request to url may go: plain HTTP only to the local network,
     * as every request of this class.
     */
    fun allows(url: String): Boolean = url.toHttpUrl().let { it.isHttps || ServerAddress.isLocal(it.host) }

    /** The connections every account's requests share, for requests made outside this class. */
    val callFactory: OkHttpClient get() = http

    /**
     * A Book's cover at size pixels, keyed by its cover version so the
     * server sends it as immutable.
     */
    suspend fun cover(bookId: Long, version: String, size: Int, renderKey: String): ByteArray =
        data("mobile/books/$bookId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false)

    /** A File's own cover at size pixels, keyed by its cover version. */
    suspend fun fileCover(fileId: Long, version: String, size: Int, renderKey: String): ByteArray =
        data("mobile/files/$fileId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false)

    /**
     * A CBZ's pages, in the server's order, from a server that lists them
     * apart from the feed (`page_lists`). Listing a large archive takes the
     * server a moment, but one that takes longer than a few seconds is
     * treated as unreachable, so a sync isn't held up by it.
     */
    suspend fun pageList(fileId: Long): List<String> =
        pageListResponse(data("mobile/files/$fileId/pages", timeoutSeconds = PAGE_LIST_TIMEOUT_SECONDS)).pages

    /** A CBZ's or PDF's page at size pixels across, as an image, for the File page's grid of pages before the File is downloaded. */
    suspend fun pageThumbnail(fileId: Long, page: Int, size: Int): ByteArray =
        data("mobile/files/$fileId/pages/$page", query = listOf("size" to size.toString()), readsCapabilities = false)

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

    /** With flagsUnsent, a failure before any of the request reached the server comes as [RequestNotSent]. */
    private suspend fun data(
        path: String, method: String = "GET", query: List<Pair<String, String>> = emptyList(), body: String? = null,
        readsCapabilities: Boolean = true, timeoutSeconds: Long? = null, check: Boolean = false, flagsUnsent: Boolean = false,
    ): ByteArray {
        fun unsent(error: ApiError): Exception = if (flagsUnsent) RequestNotSent(error) else error
        // Known not to answer: fail at once rather than wait out a timeout.
        // A check is how it's found again.
        if (!check && !reachability.allowsRequests) throw unsent(ApiError.Unreachable("offline"))
        val request = request(path, method, query, body)
        // Plain HTTP goes to the local network only, whatever asked for it.
        if (!request.url.isHttps && !ServerAddress.isLocal(request.url.host)) {
            throw unsent(ApiError.Unreachable("plain HTTP to ${request.url.host}"))
        }
        val call = http.newCall(request)
        if (timeoutSeconds != null) call.timeout().timeout(timeoutSeconds, TimeUnit.SECONDS)
        val response = try {
            call.answer()
        } catch (error: IOException) {
            coroutineContext.ensureActive()
            reachability.failed(error)
            throw if (ConnectionRules.neverSent(error)) unsent(transportError(error)) else transportError(error)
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

    @Serializable
    private data class PageListShape(val pages: List<String>)

    @Serializable
    private data class StatsShape(@SerialName("time_zone") val timeZone: String, val totals: Map<String, Double?>)

    @Serializable
    private data class HeatmapShape(val today: String, val from: String, val to: String, val days: List<StatsDay>)

    @Serializable
    private data class CalendarShape(val year: Long, val month: Long, val books: List<StatsBookRef>)

    @Serializable
    private data class DayShape(val day: String, @SerialName("time_zone") val timeZone: String, val sessions: List<StatsDaySession>)

    @Serializable
    private data class JournalShape(val results: List<Result>) {
        @Serializable
        data class Result(val id: String, val result: String)
    }

    companion object {
        private val JSON_TYPE = "application/json".toMediaType()

        /** Where a transfer into into keeps the name of the copy it's fetching. */
        fun validatorFile(into: File): File = File(into.path + ".validator")

        /** Where a Content-Range ("bytes 400-999/1000") starts, or null. */
        internal fun rangeStart(header: String?): Long? =
            header?.removePrefix("bytes ")?.substringBefore('-')?.trim()?.toLongOrNull()

        /** The whole File's size a Content-Range ("bytes 400-999/1000") names, or null. */
        internal fun rangeTotal(header: String?): Long? = header?.substringAfterLast('/', "")?.trim()?.toLongOrNull()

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

        /** How long the server may take to build a File to share. */
        const val SHARE_TIMEOUT_SECONDS = 15 * 60L

        private const val BUFFER = 64 * 1024

        /**
         * The name a Content-Disposition header gives a file, preferring its
         * UTF-8 form, with any folder taken off, or null without one.
         */
        fun filename(disposition: String?): String? {
            if (disposition == null) return null
            val extended = Regex("(?i)filename\\*\\s*=\\s*(?:UTF-8|utf-8)''([^;]+)").find(disposition)?.groupValues?.get(1)?.let {
                try {
                    URLDecoder.decode(it.trim().replace("+", "%2B"), "UTF-8")
                } catch (_: IllegalArgumentException) {
                    null
                }
            }
            val plain = Regex("(?i)filename\\s*=\\s*(\"([^\"]*)\"|[^;]+)").find(disposition)?.let { match ->
                match.groupValues[2].ifEmpty { match.groupValues[1] }.trim()
            }
            return (extended ?: plain)?.replace('/', '-')?.replace('\\', '-')?.trim()?.takeIf { it.isNotEmpty() && it != "." && it != ".." }
        }

        /** A journal answer, which has a result for every event sent. */
        fun journalResponse(body: ByteArray, sent: Int): JournalResponse {
            val text = body.decodeToString()
            parse { strict.decodeFromString(JournalShape.serializer(), text) }?.takeIf { it.results.size == sent }
                ?: throw ApiError.ServerPredatesApp
            return parse { ShishoJson.decodeFromString(JournalResponse.serializer(), text) } ?: throw ApiError.ServerPredatesApp
        }

        /** A CBZ's pages, which always come as a list of names. */
        fun pageListResponse(body: ByteArray): PageList = shaped(body, PageListShape.serializer(), PageList.serializer())

        /** How long a CBZ's pages may take to list before the server counts as unreachable. */
        const val PAGE_LIST_TIMEOUT_SECONDS = 10L

        /** Reading Stats, which always have their time zone and totals. */
        fun statsResponse(body: ByteArray): StatsResponse = shaped(body, StatsShape.serializer(), StatsResponse.serializer())

        /** A heatmap, which always has its window and days. */
        fun statsHeatmapResponse(body: ByteArray): StatsHeatmapResponse = shaped(body, HeatmapShape.serializer(), StatsHeatmapResponse.serializer())

        /** A month of the calendar, which always names itself and its Books. */
        fun statsCalendarResponse(body: ByteArray): StatsCalendarResponse =
            shaped(body, CalendarShape.serializer(), StatsCalendarResponse.serializer())

        /** A day's detail, which always has its day, time zone, and Sessions. */
        fun statsDayResponse(body: ByteArray): StatsDayResponse = shaped(body, DayShape.serializer(), StatsDayResponse.serializer())

        /** body as T, once it has shape's fields, which only Shisho sends. */
        private fun <S, T> shaped(body: ByteArray, shape: kotlinx.serialization.KSerializer<S>, type: kotlinx.serialization.KSerializer<T>): T {
            val text = body.decodeToString()
            parse { strict.decodeFromString(shape, text) } ?: throw ApiError.ServerPredatesApp
            return parse { ShishoJson.decodeFromString(type, text) } ?: throw ApiError.ServerPredatesApp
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
