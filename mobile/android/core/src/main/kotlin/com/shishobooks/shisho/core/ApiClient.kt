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
import com.shishobooks.shisho.api.shishoapp.ServerInfo
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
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
import okhttp3.Headers
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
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
import kotlin.time.Duration.Companion.seconds

/**
 * The one HTTP layer every request of one account goes through. Nothing is
 * cached, so every response the app reads capabilities from came from the
 * server (ADR 0020). The device's trust store, including root certificates
 * the user installed, checks HTTPS (network_security_config.xml).
 *
 * An account reaches its server at one or more Server Addresses, in order of
 * preference. Requests go to the address in use: the most preferred one that
 * last answered `/mobile/server` as the account's server. Nothing carrying
 * the credential goes to an address before it has.
 */
class ApiClient private constructor(
    addresses: List<String>,
    inUse: String?,
    private val credential: String?,
    private val installation: Installation,
    instanceId: String,
    appProtocol: Int,
    /** Called with each capability list a server response carries, from any thread. */
    private val onCapabilities: ((List<String>) -> Unit)?,
    /** Called once with the instance an account without one learns. */
    private val onInstance: ((String) -> Unit)?,
    /**
     * Called when a check finds no address answering as the account's
     * server, and another server answering where the account's must have
     * been set up again, from any thread.
     */
    private val onServerReplaced: (() -> Unit)?,
) {
    /**
     * An account's client, which uses none of its addresses until a check
     * finds the one that answers as its server.
     */
    constructor(
        addresses: List<String>, credential: String?, installation: Installation, instanceId: String = "", appProtocol: Int = AppProtocol.FIRST,
        onCapabilities: ((List<String>) -> Unit)? = null, onInstance: ((String) -> Unit)? = null, onServerReplaced: (() -> Unit)? = null,
    ) : this(addresses, null, credential, installation, instanceId, appProtocol, onCapabilities, onInstance, onServerReplaced)

    /**
     * A client for one address, in use from the start: a sign-in's, which is
     * the server's answer there itself, or one for a Device just signed in.
     */
    constructor(
        baseUrl: String, credential: String?, installation: Installation, instanceId: String = "", appProtocol: Int = AppProtocol.FIRST,
        onCapabilities: ((List<String>) -> Unit)? = null, onInstance: ((String) -> Unit)? = null,
    ) : this(listOf(baseUrl), baseUrl, credential, installation, instanceId, appProtocol, onCapabilities, onInstance, null)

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

    /**
     * The app protocol every request names (ADR 0020), the account's choice
     * for its server ([AppProtocol.choose]), which changes when the
     * server's range does.
     */
    @Volatile
    var speaks: Int = appProtocol
        private set

    /** Names appProtocol on every request from now on, the player's included. */
    fun speak(appProtocol: Int) {
        speaks = appProtocol
    }

    private var addressList = addresses
    private var inUse = inUse
    private var addressObserver: ((String?) -> Unit)? = null

    /** The check running, which a check asked for meanwhile joins. */
    private var running: CheckRun? = null

    /**
     * Counts changes to the addresses and to the device's network, so a
     * check of older addresses, or made on the network before, decides
     * nothing.
     */
    private var generation = 0

    /**
     * The Download transfers running, by the address each goes to, so one at
     * an address that stops being trusted ([networkChanged]), or that another
     * server answers at, can be cut off.
     */
    private val transfers = mutableMapOf<Call, String>()

    /** Transfers cut off for that, which carry on at the address in use. */
    private val cutOff = mutableSetOf<Call>()

    /** Why the last check found no address, which a request that can't go fails with. */
    private var lastProblem: ApiError? = null

    /** Where checks run, apart from whoever asked for them, so one leaving doesn't stop it for the others. */
    private val checks = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    private class CheckRun(val addresses: List<String>, val generation: Int, val result: CompletableDeferred<Boolean> = CompletableDeferred())

    /** The account's addresses, in order of preference. */
    val addresses: List<String> get() = synchronized(lock) { addressList }

    /** The address requests go to now, or null with none answering as the account's server. */
    val addressInUse: String? get() = synchronized(lock) { inUse }

    /** Called with the address in use whenever it changes, from any thread. */
    fun observeAddress(handler: (String?) -> Unit) {
        synchronized(lock) { addressObserver = handler }
    }

    /**
     * Puts addresses in place of the account's, keeping the one in use while
     * it's still listed. The caller checks again after.
     */
    fun setAddresses(addresses: List<String>) {
        val (changed, observer) = synchronized(lock) {
            addressList = addresses
            generation++
            val before = inUse
            if (inUse !in addresses) inUse = null
            (before != inUse) to addressObserver
        }
        if (changed) observer?.invoke(null)
    }

    // Requests

    /**
     * The server info: the app protocols the server accepts, and what it
     * offers the protocol this request names. It needs no sign-in, so a
     * sign-in reads it first to pick the protocol to sign in with.
     */
    suspend fun serverInfo(): ServerInfo {
        val body = data("mobile/server", readsCapabilities = false)
        val info = parse { ShishoJson.decodeFromString(ServerInfo.serializer(), body.decodeToString()) }
        if (info == null || info.protocolMax <= 0) throw ApiError.ServerPredatesApp
        return info
    }

    /**
     * Signs in, sending newPassword (PasswordReset) only when there's one,
     * since a server that doesn't list it refuses the field.
     */
    suspend fun signIn(username: String, password: String, newPassword: String? = null): SignInResponse {
        val payload = SignInPayload(
            username = username, password = password, installationId = installation.id,
            deviceName = installation.deviceName, appVersion = installation.appVersion, newPassword = newPassword,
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

    /** How an address answered a check of who's there. */
    sealed interface Probe {
        /** As a Shisho server, with its instance id. */
        data class Answered(val instanceId: String) : Probe

        /**
         * Not as a Shisho server, with why. answered says the address gave
         * an answer, such as from a proxy in front of the server, or a
         * certificate the device doesn't trust, rather than none at all.
         */
        data class Failed(val error: ApiError, val answered: Boolean) : Probe
    }

    /**
     * Asks who's at address, quickly, naming the app but not the account:
     * no credential and no instance go with it, since it may not be the
     * account's server at all.
     */
    suspend fun probe(address: String): Probe {
        val url = address.toHttpUrlOrNull()?.newBuilder()?.addPathSegments("mobile/server")?.build()
            ?: return Probe.Failed(ApiError.Unreachable("not an address"), answered = false)
        if (!url.isHttps && !ServerAddress.isLocal(url.host)) return Probe.Failed(ApiError.Unreachable("plain HTTP to ${url.host}"), answered = false)
        val request = Request.Builder().url(url).headers(identityHeaders(account = false)).header("Accept", "application/json").build()
        val call = http.newCall(request)
        call.timeout().timeout(PROBE_TIMEOUT_SECONDS, TimeUnit.SECONDS)
        val response = try {
            call.answer()
        } catch (error: IOException) {
            coroutineContext.ensureActive()
            return Probe.Failed(transportError(error), answered = !ConnectionRules.meansUnreachable(error))
        }
        if (!response.ok) return Probe.Failed(probeError(response.status, response.headers, response.body), answered = true)
        val info = parse { ShishoJson.decodeFromString(ServerInfo.serializer(), response.body.decodeToString()) }
        if (info == null || info.instanceId.isEmpty()) return Probe.Failed(ApiError.ServerPredatesApp, answered = true)
        return Probe.Answered(info.instanceId)
    }

    /**
     * Finds the address to use: asks every address at once, quickly, and
     * uses the most preferred that answers as the account's server, or none.
     * Whether one does. A check asked for while one runs joins it, unless
     * the addresses changed meanwhile.
     */
    suspend fun checkServer(): Boolean {
        val run = synchronized(lock) {
            running?.takeIf { it.generation == generation } ?: CheckRun(addressList, generation).also { run ->
                running = run
                checks.launch {
                    try {
                        run.result.complete(check(run))
                    } catch (error: Throwable) {
                        synchronized(lock) { if (running === run) running = null }
                        run.result.completeExceptionally(error)
                    }
                }
            }
        }
        return run.result.await()
    }

    /**
     * The device's network changed, to none when available is false. A plain
     * HTTP local address in use answered on the network before, and on this
     * one can be someone else's server, so it isn't used again until it
     * answers again; the caller checks. An HTTPS address stays, its
     * certificate saying whose it is, unless there's no network at all. A
     * check running was made on the network before, so it decides nothing.
     *
     * On a network, transfers to any plain HTTP local address stop too,
     * since what answers there may not be the server any more, even at one
     * no longer in use, or no longer listed, that a transfer kept going at:
     * Downloads carry on at the address in use once one answers, and the
     * caller stops a stream from one. With none, nothing can reach them, so
     * a stream plays on what it has until the next network says.
     */
    fun networkChanged(available: Boolean = true) {
        val observer = synchronized(lock) {
            generation++
            if (available) cutOff { !ServerAddresses.trusted(it) }
            val current = inUse
            val drop = current != null && (!available || !ServerAddresses.trusted(current))
            if (drop) inUse = null
            addressObserver.takeIf { drop }
        }
        observer?.invoke(null)
    }

    /** Cuts off the transfers at addresses that match, which carry on at the address in use. Called holding the lock. */
    private fun cutOff(matches: (String) -> Boolean) {
        for ((call, address) in transfers) {
            if (matches(address)) {
                cutOff += call
                call.cancel()
            }
        }
    }

    /**
     * Whether a transfer that failed at address carries on instead: another
     * address took over since, so the failure says nothing of the server.
     */
    private fun movedOnFrom(address: String): Boolean = synchronized(lock) { inUse != null && inUse != address }

    /** Whether call was cut off by a network change, rather than failing. */
    private fun wasCutOff(call: Call): Boolean = synchronized(lock) { cutOff.remove(call) }

    /** Starts a check, for whoever needs its answer next. */
    private fun checkSoon() {
        checks.launch { checkServer() }
    }

    private suspend fun check(run: CheckRun): Boolean {
        val addresses = run.addresses
        val distinct = addresses.distinct()
        val instance = synchronized(lock) { instance }
        val probes = mutableMapOf<String, Probe>()
        val answers = mutableMapOf<String, ServerAddresses.Answer>()
        coroutineScope {
            // Null once the more preferred addresses have had their wait.
            val heard = Channel<Pair<String, Probe>?>(Channel.UNLIMITED)
            val asking = distinct.map { address -> launch { heard.send(address to probe(address)) } }
            val waiting = if (distinct.size > 1) {
                launch {
                    delay(PREFERRED_WAIT)
                    heard.send(null)
                }
            } else {
                null
            }
            var waited = false
            // Done once nothing more preferred can still answer, rather than
            // waiting out the timeout for addresses after the one to use.
            while (probes.size < distinct.size && !ServerAddresses.settled(addresses, answers, waited)) {
                val next = heard.receive()
                if (next == null) {
                    waited = true
                    continue
                }
                val (address, probe) = next
                probes[address] = probe
                answers[address] = ServerAddresses.answer((probe as? Probe.Answered)?.instanceId, instance)
            }
            asking.forEach { it.cancel() }
            waiting?.cancel()
        }
        // The address is the one that answers as the same server, rather than
        // one picked by the Wi-Fi network's name, as some apps do. Reading
        // that name on Android needs ACCESS_FINE_LOCATION with Location on
        // for the whole phone and a precise-location declaration in the Play
        // Console, and in the background "Allow all the time", which users
        // can only grant in system settings and which has its own Play
        // review. Asking every address needs no permission, works in the
        // background, and treats a VPN's address as just another. What it
        // costs: right after a network change, an address that doesn't
        // answer holds up a less preferred one that does for up to
        // PREFERRED_WAIT, and a check where none answers lasts the timeout.
        // Whatever this check decides, nothing more goes where another
        // server answered.
        val others = answers.filterValues { it == ServerAddresses.Answer.Other }.keys
        if (others.isNotEmpty()) synchronized(lock) { cutOff { it in others } }
        val choice = ServerAddresses.choose(addresses, answers)
        val chosen = (choice as? ServerAddresses.Choice.Use)?.address
        val replaced = choice is ServerAddresses.Choice.None && choice.replaced
        var stale = false
        val (changed, observer) = synchronized(lock) {
            if (running === run) running = null
            if (generation != run.generation) {
                stale = true
                return@synchronized false to null
            }
            val before = inUse
            inUse = chosen
            lastProblem = when {
                chosen != null -> null
                replaced -> ApiError.ServerReplaced
                else -> problem(addresses, probes)
            }
            (before != chosen) to addressObserver
        }
        // The addresses changed while it ran: checked again with them.
        if (stale) return checkServer()
        if (changed) observer?.invoke(chosen)
        when {
            chosen != null -> reachability.answered()
            // An answer that isn't the server's, as from a proxy in front of
            // it, is said as a request would say it, not as no answer.
            !replaced && addresses.any { (probes[it] as? Probe.Failed)?.answered == true } -> reachability.answered()
            else -> reachability.notAnswering()
        }
        if (replaced) onServerReplaced?.invoke()
        return chosen != null
    }

    /**
     * Why no address answered as the server, as the most preferred one that
     * gave an answer says it, or else the most preferred one's failure.
     */
    private fun problem(addresses: List<String>, probes: Map<String, Probe>): ApiError {
        val failed = addresses.mapNotNull { probes[it] as? Probe.Failed }
        return (failed.firstOrNull { it.answered } ?: failed.firstOrNull())?.error ?: ApiError.Unreachable("no address answers as this server")
    }

    /**
     * The address a request goes to: the one in use, or, with none, the one a
     * check finds. With none still, it fails with why, sending nothing.
     */
    private suspend fun address(): String {
        synchronized(lock) { inUse }?.let { return it }
        checkServer()
        synchronized(lock) {
            inUse?.let { return it }
            throw lastProblem ?: ApiError.Unreachable("no address answers as this server")
        }
    }

    private fun isInUse(address: String): Boolean = synchronized(lock) { inUse == address }

    /**
     * What a request made at address does about an answer from another
     * server there. At a local address of an account that has one on the
     * internet, that's someone else's server on this network: the address
     * stops being used, and another is looked for. Elsewhere the account's
     * server was set up again.
     */
    private fun anotherServerAt(address: String): ApiError {
        synchronized(lock) { cutOff { it == address } }
        // An answer from an address no longer in use, as one removed, or left
        // for another while the request waited, says nothing of the account's
        // server.
        if (isInUse(address) && ServerAddresses.replacedAt(address, addresses)) return ApiError.ServerReplaced
        val observer = synchronized(lock) {
            if (inUse != address) return@synchronized null
            inUse = null
            // A check running may have heard it answer as the account's
            // server, before this.
            generation++
            addressObserver
        }
        observer?.invoke(null)
        checkSoon()
        return ApiError.Unreachable("another server answers at this address")
    }

    /**
     * A request's failure to get an answer at address, which says something
     * of the server only while it's in use. With other addresses, the check
     * says whether the server can be reached, so switching to another
     * doesn't first say it can't.
     */
    private fun failedAt(address: String, error: IOException) {
        val only = synchronized(lock) {
            if (inUse != address) return
            addressList.size == 1
        }
        if (only) reachability.failed(error)
        // Another address may answer.
        if (ConnectionRules.meansUnreachable(error)) checkSoon()
    }

    /**
     * A stream from address failed. At the address in use, another address
     * may answer, so a check looks; one at an address used before says
     * nothing of the one in use now.
     */
    fun streamFailed(address: String) {
        if (isInUse(address)) checkSoon()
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

    /**
     * A File fetched to the device: how many bytes it has, the name the
     * server gave it, and what it served it as.
     */
    data class Fetched(val bytes: Long, val filename: String?, val contentType: String? = null)

    /**
     * Downloads a File as it is into into, carrying on from what's there
     * already when the server can (Range), and starting over when it can't.
     * progress hears how far it has got, from 0 to 1, or null before the
     * size is known. The name of the copy it came from stays beside it
     * ([validatorFile]) for the caller to delete once it has kept the File,
     * so a transfer stopped between the two finds it has all of it.
     */
    suspend fun download(fileId: Long, into: File, progress: (Double?) -> Unit = {}): Fetched =
        transfer("mobile/files/$fileId/download", into, resume = true, timeoutSeconds = null, progress = progress)

    /**
     * Downloads one of an audiobook File's Tracks into into, from a server
     * speaking app protocol 2 (ADR 0037), as [download] does a File.
     */
    suspend fun downloadTrack(fileId: Long, trackId: Long, into: File, progress: (Double?) -> Unit = {}): Fetched =
        transfer("mobile/files/$fileId/tracks/$trackId/download", into, resume = true, timeoutSeconds = null, progress = progress)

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
            // Once more after what's there turns out not to fit. A network
            // change that cuts it off isn't counted: each one carries on from
            // what's there, however many there are.
            var startedOver = 0
            while (startedOver < 2) {
                // Wherever the account's server is now, so a transfer started
                // again after being cut off carries on from what's there at
                // the address in use.
                val address = address()
                val base = request(address, path, "GET", emptyList(), null)
                if (!base.url.isHttps && !ServerAddress.isLocal(base.url.host)) throw ApiError.Unreachable("plain HTTP to ${base.url.host}")
                val copy = if (from > 0 && validator.exists()) validator.readText() else null
                val request = base.newBuilder().header("Accept", "*/*").apply {
                    if (from > 0) header("Range", "bytes=$from-")
                    if (copy != null) header("If-Range", copy)
                }.build()
                val call = http.newCall(request)
                // Only while it's still in use, as a network change since it
                // was read may have stopped it being, so the transfer looks
                // again.
                val registered = synchronized(lock) { (inUse == address).also { if (it) transfers[call] = address } }
                if (!registered) continue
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
                            if (wasCutOff(call) || movedOnFrom(address)) return@coroutineScope null
                            failedAt(address, error)
                            throw transportError(error)
                        }
                        if (isInUse(address)) reachability.answered()
                        response.use {
                            val served = response.header("X-Shisho-Instance")
                            val instance = synchronized(lock) { instance }
                            if (!served.isNullOrEmpty() && instance.isNotEmpty() && served != instance) throw anotherServerAt(address)
                            // A part that doesn't start where what's there
                            // ends can't be appended to it.
                            val followsOn = response.code != 206 || rangeStart(response.header("Content-Range")) == from
                            when {
                                // What's there is the whole of this copy, as when
                                // a transfer stopped after its last byte, before
                                // it was kept: it's done.
                                response.code == 416 && from > 0 && copy != null && rangeTotal(response.header("Content-Range")) == from ->
                                    return@coroutineScope Fetched(from, null)
                                // Not a part of this one: start over.
                                (response.code == 416 && from > 0) || !followsOn -> {
                                    into.delete()
                                    from = 0
                                    startedOver++
                                    return@coroutineScope null
                                }
                                !response.isSuccessful -> throw errorAt(address, errorFor(response.code, HEADERS.associateWith { response.header(it) }, response.body.bytes()))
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
                                // Cut off by a network change, or failed at
                                // an address since left for another: it
                                // carries on from here at the one in use.
                                if (wasCutOff(call) || movedOnFrom(address)) {
                                    from = if (resume && validator.exists()) into.length() else 0
                                    return@coroutineScope null
                                }
                                failedAt(address, error)
                                throw transportError(error)
                            }
                            if (total != null && got != total) throw ApiError.Unreachable("ended after $got of $total bytes")
                            // The copy's name stays until the caller keeps the
                            // File (download), so one stopped before that
                            // still knows it has the whole of it.
                            progress(1.0)
                            Fetched(got, filename(response.header("Content-Disposition")), response.header("Content-Type"))
                        }
                    } finally {
                        stopping.cancel()
                        synchronized(lock) {
                            transfers.remove(call)
                            cutOff.remove(call)
                        }
                    }
                }
                if (fetched != null) return@withContext fetched
            }
            throw ApiError.Server(416, "HTTP 416")
        }

    /**
     * A File's address on the server for the player or a Download, at the
     * address in use: its bytes as they are ("download"), for playing
     * ("stream"), or as the server generates it to share ("share"). Null
     * with no address answering as the account's server; [checkServer]
     * finds one. Requests to it carry [identity]. address names the one to
     * use, as one read once with what's built from it.
     */
    fun fileUrl(fileId: Long, kind: String, address: String? = addressInUse): String? =
        address?.toHttpUrl()?.newBuilder()?.addPathSegments("mobile/files/$fileId/$kind")?.build()?.toString()

    /**
     * One of an audiobook File's Tracks on the server, from one speaking app
     * protocol 2 (ADR 0037), as [fileUrl] gives a File: "download" or
     * "stream".
     */
    fun trackUrl(fileId: Long, trackId: Long, kind: String, address: String? = addressInUse): String? =
        address?.toHttpUrl()?.newBuilder()?.addPathSegments("mobile/files/$fileId/tracks/$trackId/$kind")?.build()?.toString()

    /**
     * The headers every request names the app and the account with, for
     * requests made outside this class, such as the player's, which go only
     * to the address in use.
     */
    fun identity(): Map<String, String> = identityHeaders(account = true).toMap()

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
        data("mobile/books/$bookId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false, image = true)

    /** A File's own cover at size pixels, keyed by its cover version. */
    suspend fun fileCover(fileId: Long, version: String, size: Int, renderKey: String): ByteArray =
        data("mobile/files/$fileId/cover", query = coverQuery(version, size, renderKey), readsCapabilities = false, image = true)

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

    private fun request(address: String, path: String, method: String, query: List<Pair<String, String>>, body: String?): Request {
        val url = address.toHttpUrl().newBuilder().addPathSegments(path)
        for ((name, value) in query) url.addQueryParameter(name, value)
        return Request.Builder().url(url.build())
            .method(method, body?.toRequestBody(JSON_TYPE))
            .headers(identityHeaders(account = true))
            .header("Accept", "application/json")
            .build()
    }

    /** What names the app, and with account, the account: its credential and instance. */
    private fun identityHeaders(account: Boolean): Headers {
        val headers = Headers.Builder()
            .add("X-Shisho-App-Protocol", speaks.toString())
            // For the server's access log.
            .add("X-Shisho-App-Version", installation.appVersion)
            // For the Device list, which names the app's platform.
            .add("X-Shisho-App-Platform", Installation.PLATFORM)
        if (account) {
            credential?.let { headers.add("Authorization", "Bearer $it") }
            val instance = synchronized(lock) { instance }
            if (instance.isNotEmpty()) headers.add("X-Shisho-Instance", instance)
        }
        return headers.build()
    }

    /**
     * With flagsUnsent, a failure before any of the request reached the
     * server comes as [RequestNotSent]. With image, a page of text fails, as
     * one from a proxy, which would be kept on the device as a cover and
     * never fetched again. Any other type may be an image: the server sends
     * a cover it can't make smaller as it is, in formats it may not name.
     */
    private suspend fun data(
        path: String, method: String = "GET", query: List<Pair<String, String>> = emptyList(), body: String? = null,
        readsCapabilities: Boolean = true, timeoutSeconds: Long? = null, check: Boolean = false, flagsUnsent: Boolean = false,
        image: Boolean = false,
    ): ByteArray {
        fun unsent(error: ApiError): Exception = if (flagsUnsent) RequestNotSent(error) else error
        // Known not to answer: fail at once rather than wait out a timeout.
        // A check is how it's found again.
        if (!check && !reachability.allowsRequests) throw unsent(ApiError.Unreachable("offline"))
        val address = try {
            address()
        } catch (error: ApiError) {
            throw unsent(error)
        }
        val request = request(address, path, method, query, body)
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
            failedAt(address, error)
            throw if (ConnectionRules.neverSent(error)) unsent(transportError(error)) else transportError(error)
        }
        // A request still on an address since left says nothing of the one in use.
        if (isInUse(address)) reachability.answered()
        if (readsCapabilities) {
            response.headers["X-Shisho-Capabilities"]?.let { listed ->
                // What the list means depends on the protocol this request
                // named, which may have changed since.
                val named = request.header("X-Shisho-App-Protocol")?.toIntOrNull() ?: AppProtocol.FIRST
                onCapabilities?.invoke(AppProtocol.capabilities(listed.split(",").map { it.trim() }.filter { it.isNotEmpty() }, named))
            }
        }
        response.headers["X-Shisho-Instance"]?.takeIf { it.isNotEmpty() }?.let { served ->
            // The server refuses a request naming another instance, but
            // something in front of it may drop the header, so an answer from
            // another instance is refused here too, before anything reads it.
            var another = false
            val adopted = synchronized(lock) {
                when {
                    instance.isNotEmpty() && instance != served -> {
                        another = true
                        false
                    }
                    // Only an answer that took the credential is from the
                    // account's server: one set up again refuses it.
                    instance.isEmpty() && response.ok -> {
                        instance = served
                        true
                    }
                    else -> false
                }
            }
            if (another) throw anotherServerAt(address)
            if (adopted) onInstance?.invoke(served)
        }
        if (response.ok) {
            if (image && response.headers["Content-Type"]?.startsWith("text/", ignoreCase = true) != false) throw ApiError.BlockedByProxy
            return response.body
        }
        throw errorAt(address, errorFor(response.status, response.headers, response.body))
    }

    /** error as a request at address says it: a refusal for naming another instance is another server there. */
    private fun errorAt(address: String, error: ApiError): ApiError = if (error is ApiError.ServerReplaced) anotherServerAt(address) else error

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

        /**
         * How long a check of an address waits for it to answer, long enough
         * that a slow connection, or a busy phone, isn't taken for none.
         */
        const val PROBE_TIMEOUT_SECONDS = 5L

        /**
         * How long from the start of a check more preferred addresses get
         * before a less preferred one that answered as the server is used: a
         * home address away from home may never answer, and the check goes on
         * without it.
         */
        val PREFERRED_WAIT = 2.seconds

        /** The response headers the app reads. */
        private val HEADERS = listOf("X-Shisho-Capabilities", "X-Shisho-Instance", "X-Shisho-Server-Version", "Location", "Content-Type")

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

        /**
         * Why an address refused a check. Shisho answers it without a
         * credential, so a refusal that would end the account's sign-in, or
         * say it was set up again, came from whatever is at the address,
         * which hasn't said it's the account's server: it says only that
         * something is in the way.
         */
        fun probeError(status: Int, headers: Map<String, String?>, body: ByteArray): ApiError =
            when (val error = errorFor(status, headers, body)) {
                ApiError.SignedOut, ApiError.ServerReplaced, ApiError.NoAccess, ApiError.PasswordResetRequired, ApiError.WrongPassword ->
                    ApiError.BlockedByProxy
                else -> error
            }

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
