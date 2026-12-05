package com.shishobooks.shisho.reader

import android.annotation.SuppressLint
import android.content.Context
import android.content.MutableContextWrapper
import android.graphics.Color
import android.view.View
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import com.shishobooks.shisho.BuildConfig
import com.shishobooks.shisho.core.ByteRange
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.PageLocation
import com.shishobooks.shisho.core.ReaderLinks
import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

/**
 * Serves the reader's pages over one origin: the reader's own page and
 * script, the web reader's vendored foliate-js and fonts from the app's
 * assets, fonts imported from the device, and the book (ADR 0026). WebView
 * asks from its own threads, so the book's file is read there.
 */
class ReaderAssets(private val context: Context, private val fonts: ImportedFontStore) {
    /**
     * The book, opened once for the reader: the File can be replaced or
     * removed while it's open, as a sync downloads a new version, and reads
     * from this keep the one the page opened.
     */
    @Volatile
    var book: FileChannel? = null

    fun serve(request: WebResourceRequest): WebResourceResponse? {
        val url = request.url
        if (url.host != HOST) return null
        val path = url.path.orEmpty()
        if (path == "/book") return serveBook(request.requestHeaders["Range"] ?: request.requestHeaders["range"])
        // A font imported from the device, by id (ImportedFontStore).
        val segments = url.pathSegments
        if (segments.size == 2 && segments[0] == "imported-fonts") {
            val file = segments[1].toIntOrNull()?.let(fonts::file)?.takeIf(File::exists) ?: return missing()
            return WebResourceResponse("application/octet-stream", null, 200, "OK", headers(file.length()) + NO_SNIFF, file.inputStream())
        }
        // Only the reader's own folders, never a path out of them.
        if (segments.firstOrNull() !in SERVED) return missing()
        val asset = segments.filter { it != ".." && it.isNotEmpty() }.joinToString("/")
        val stream = try {
            context.assets.open(asset)
        } catch (_: IOException) {
            return missing()
        }
        val type = TYPES[asset.substringAfterLast('.', "")] ?: "application/octet-stream"
        return WebResourceResponse(type, if (type.startsWith("text/")) "utf-8" else null, 200, "OK", emptyMap(), stream)
    }

    /**
     * The part of the book the page asked for with a Range header, as the
     * web reader reads one from the server (app/libraries/rangeFile.ts), so
     * no WebView holds a whole book: a photo cookbook runs to hundreds of
     * megabytes, and three WebViews each read it.
     */
    private fun serveBook(header: String?): WebResourceResponse {
        val channel = book ?: return missing()
        val size = try {
            channel.size()
        } catch (_: IOException) {
            return missing()
        }
        val range = ByteRange.parse(header, size) ?: return WebResourceResponse(
            "application/octet-stream", null, 416, "Range Not Satisfiable", mapOf("Content-Range" to "bytes */$size"), ByteArrayInputStream(ByteArray(0)),
        )
        val length = range.length
        // Reads at a position, which several requests share safely.
        val stream = object : InputStream() {
            private var position = range.start
            private var left = length

            override fun read(): Int {
                val one = ByteArray(1)
                return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xFF
            }

            override fun read(buffer: ByteArray, offset: Int, count: Int): Int {
                if (left <= 0) return -1
                val read = channel.read(ByteBuffer.wrap(buffer, offset, minOf(count.toLong(), left).toInt()), position)
                if (read < 0) return -1
                position += read
                left -= read
                return read
            }
        }
        val headers = headers(length) + ("Content-Range" to range.contentRange(size))
        return WebResourceResponse("application/octet-stream", null, 206, "Partial Content", headers, stream)
    }

    private fun headers(length: Long) = mapOf("Content-Length" to length.toString())

    private fun missing() = WebResourceResponse("text/plain", "utf-8", 404, "Not Found", emptyMap(), ByteArrayInputStream(ByteArray(0)))

    companion object {
        /** The origin every page and the files it loads share: one WebView keeps for its own assets, which never reaches the network. */
        const val HOST = "appassets.androidplatform.net"
        const val ORIGIN = "https://$HOST"
        const val PAGE_URL = "$ORIGIN/ReaderWeb/reader.html"

        /** Where the page fetches the book from. */
        const val BOOK_URL = "$ORIGIN/book"

        /** Where the page loads a font imported from the device. */
        fun importedFontUrl(id: Int) = "$ORIGIN/imported-fonts/$id"

        /** The folders the reader's assets are in (CopyReaderAssets). */
        private val SERVED = setOf("ReaderWeb", "foliate", "fonts")

        /** A font is only ever a font, never a script a page could run. */
        private val NO_SNIFF = mapOf("X-Content-Type-Options" to "nosniff")

        private val TYPES = mapOf(
            "html" to "text/html", "js" to "text/javascript", "css" to "text/css", "woff2" to "font/woff2", "ttf" to "font/ttf",
            "otf" to "font/otf", "txt" to "text/plain",
        )
    }
}

/**
 * One WebView running foliate through ReaderWeb/reader.js. WebView ends a
 * page's renderer under memory pressure, which leaves that WebView unusable:
 * [reload] puts a new one in its place, which [onReplaced] hands the pager.
 */
@SuppressLint("SetJavaScriptEnabled")
class ReaderPage(private val context: MutableContextWrapper, private val assets: ReaderAssets, background: Int = Color.TRANSPARENT) {
    var webView: WebView = makeWebView(background)
        private set
    private var background = background
    var onMessage: ((PageMessage) -> Unit)? = null

    /** A message from the page this app couldn't read: a change to reader.js it doesn't know yet. */
    var onUnreadable: ((String) -> Unit)? = null

    /** WebView ended the page's renderer, as under memory pressure. */
    var onTerminate: (() -> Unit)? = null

    /** The page's WebView was replaced after its renderer ended: the old one, then the new one. */
    var onReplaced: ((View, View) -> Unit)? = null
    /** The page's script is up and said so. */
    var booted = false
        private set
    private val pending = mutableListOf<String>()

    /** The last place the page reported. */
    var location = PageLocation()
        private set
    var hasSelection = false
        private set

    /** The pages' context, the activity's once they show, so a selection's menu can show. */
    fun attach(to: Context) {
        context.baseContext = to
    }

    private fun makeWebView(color: Int): WebView = WebView(context).apply {
        setBackgroundColor(color)
        isVerticalScrollBarEnabled = false
        isHorizontalScrollBarEnabled = false
        overScrollMode = View.OVER_SCROLL_NEVER
        // A tap near a link is the pager's to judge.
        isHapticFeedbackEnabled = true
        settings.apply {
            javaScriptEnabled = true
            // Nothing loads from outside the app (reader.html's policy).
            allowFileAccess = false
            allowContentAccess = false
            blockNetworkLoads = true
            cacheMode = WebSettings.LOAD_NO_CACHE
            mediaPlaybackRequiresUserGesture = true
            setSupportZoom(false)
            builtInZoomControls = false
            displayZoomControls = false
            // The page sizes its text itself; the system's font scale is the
            // reader's own setting here, as on iOS.
            textZoom = 100
            setGeolocationEnabled(false)
        }
        webViewClient = object : WebViewClient() {
            override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? =
                assets.serve(request) ?: if (request.url.scheme == "blob" || request.url.scheme == "data") null else blocked()

            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean = when {
                // Only the reader's page loads in the WebView; a book's links
                // go through the pager (activateLink).
                request.isForMainFrame -> !(request.url.host == ReaderAssets.HOST && request.url.path == "/ReaderWeb/reader.html")
                // Android asks about frames too, for blob: and other schemes:
                // foliate shows each section in one from a blob: URL.
                else -> request.url.scheme !in setOf("blob", "data", "about")
            }

            override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
                if (view === webView) onTerminate?.invoke()
                return true
            }
        }
        // A WebView too old to have it, never updated, can't hear from the
        // page: FoliateSource says the book can't open (watchBoot).
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            // Only the reader's own page, never a book's frames.
            WebViewCompat.addWebMessageListener(this, "shishoBridge", setOf(ReaderAssets.ORIGIN)) { _, message, _, isMainFrame, _ ->
                if (isMainFrame) message.data?.let(::receive)
            }
        }
        WebView.setWebContentsDebuggingEnabled(BuildConfig.DEBUG)
        loadUrl(ReaderAssets.PAGE_URL)
    }

    private fun blocked() = WebResourceResponse("text/plain", "utf-8", 403, "Forbidden", emptyMap(), ByteArrayInputStream(ByteArray(0)))

    fun setBackground(color: Int) {
        background = color
        webView.setBackgroundColor(color)
    }

    /** Runs js once the page's script is up. */
    fun call(js: String) {
        if (booted) webView.evaluateJavascript(js, null) else pending += js
    }

    /** Runs js and returns what it gives back, as JSON, or null before the script is up. */
    suspend fun evaluate(js: String): String? {
        if (!booted) return null
        // A renderer that ends first may never answer.
        return withTimeoutOrNull(EVALUATE_TIMEOUT_MS) {
            suspendCancellableCoroutine { continuation -> webView.evaluateJavascript(js) { continuation.resume(it) } }
        }
    }

    /** Starts over after the renderer ended: the next open runs in a new WebView. */
    fun reload() {
        pending.clear()
        location = PageLocation()
        hasSelection = false
        booted = false
        val old = webView
        webView = makeWebView(background)
        onReplaced?.invoke(old, webView)
        old.destroy()
    }

    /** Lets the WebView go, as the reader closes. */
    fun destroy() {
        onMessage = null
        onTerminate = null
        onReplaced = null
        (webView.parent as? android.view.ViewGroup)?.removeView(webView)
        webView.destroy()
    }

    private fun receive(body: String) {
        val message = try {
            json.decodeFromString<PageMessage>(body)
        } catch (error: Exception) {
            onUnreadable?.invoke("couldn't read a message from the page (${error.message?.take(200)}): ${body.take(200)}")
            return
        }
        when (message.type) {
            "boot" -> {
                booted = true
                pending.forEach { webView.evaluateJavascript(it, null) }
                pending.clear()
                return
            }
            "selection" -> hasSelection = message.active ?: false
        }
        message.loc?.let { location = it }
        onMessage?.invoke(message)
    }

    fun clearSelection() {
        hasSelection = false
        call("R.clearSelection()")
    }

    /** The image under (x, y), in the page's CSS pixels, from the boxes the page last reported. */
    fun image(x: Double, y: Double): Int? = location.images.orEmpty().firstOrNull { box ->
        box.size == 5 && x >= box[0] && x <= box[0] + box[2] && y >= box[1] && y <= box[1] + box[3]
    }?.get(4)?.toInt()

    /**
     * The link nearest to (x, y), in the page's CSS pixels, within slop, or
     * noteSlop for a note reference, from the boxes the page last reported,
     * so a tap needs no round trip.
     */
    fun link(x: Double, y: Double, slop: Double, noteSlop: Double): Int? = ReaderLinks.nearest(location.links.orEmpty(), x, y, slop, noteSlop)

    companion object {
        private val json = Json { ignoreUnknownKeys = true }
        private const val EVALUATE_TIMEOUT_MS = 2_000L
    }
}

/** A string as a JavaScript literal. */
fun javaScriptLiteral(value: String): String = JsonPrimitive(value).toString()
