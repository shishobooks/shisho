package com.shishobooks.shisho.core

import okhttp3.HttpUrl
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.Response

/**
 * Follows a redirect only while it stays on the same server: the same host
 * and port, or the same host moving from HTTP to HTTPS. Every request
 * carries a password or a credential, which must not be resent to wherever a
 * redirect points. A refused one is returned as it came, for
 * [ApiClient.errorFor] to explain.
 */
object RedirectPolicy : Interceptor {
    private const val MOST = 10

    fun allows(from: HttpUrl, to: HttpUrl): Boolean {
        if (from.host != to.host) return false
        return when {
            from.scheme == to.scheme -> from.port == to.port
            !from.isHttps && to.isHttps -> from.port == to.port || (from.port == 80 && to.port == 443)
            else -> false
        }
    }

    /** The request a redirect asks for, or null when it isn't one to follow. */
    fun follow(request: Request, status: Int, location: String?): Request? {
        if (status !in setOf(301, 302, 303, 307, 308) || location == null) return null
        val next = request.url.resolve(location) ?: return null
        if (!allows(request.url, next)) return null
        val builder = request.newBuilder().url(next)
        // Only a 307 or 308 repeats the method and body.
        if (status !in setOf(307, 308) && request.method !in setOf("GET", "HEAD")) {
            builder.get()
        }
        return builder.build()
    }

    override fun intercept(chain: Interceptor.Chain): Response {
        var request = chain.request()
        repeat(MOST) {
            val response = chain.proceed(request)
            val next = follow(request, response.code, response.header("Location")) ?: return response
            response.close()
            request = next
        }
        return chain.proceed(request)
    }
}
