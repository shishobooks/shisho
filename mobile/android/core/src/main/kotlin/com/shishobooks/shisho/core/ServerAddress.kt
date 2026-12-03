package com.shishobooks.shisho.core

import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** A Shisho server's address, as typed on the sign-in screen. */
data class ServerAddress private constructor(
    /** With no slash at its end, such as "https://example.com/shisho". */
    val url: String,
) {
    enum class Problem {
        Empty,
        Invalid,

        /**
         * Plain HTTP to a host on the internet, which would send the
         * password unencrypted.
         */
        InsecureHttp,
    }

    class ProblemException(val problem: Problem) : Exception(problem.name)

    companion object {
        /**
         * Reads what someone typed: a scheme is optional, and a host on the
         * local network without one gets http, anything else https. Plain
         * HTTP is allowed only to the local network.
         */
        fun parse(text: String): ServerAddress {
            val trimmed = text.trim()
            if (trimmed.isEmpty()) throw ProblemException(Problem.Empty)
            val candidate = if (trimmed.contains("://")) {
                trimmed
            } else {
                val host = bareHost(trimmed.substringBefore('/'))
                (if (isLocal(host)) "http://" else "https://") + trimmed
            }
            val parsed = candidate.toHttpUrlOrNull() ?: throw ProblemException(Problem.Invalid)
            if (!parsed.isHttps && !isLocal(parsed.host)) throw ProblemException(Problem.InsecureHttp)
            val clean = parsed.newBuilder().query(null).fragment(null).build()
            return ServerAddress(clean.toString().trimEnd('/'))
        }

        private fun bareHost(hostAndPort: String): String = when {
            hostAndPort.startsWith("[") -> hostAndPort.substringBefore(']').drop(1)
            hostAndPort.count { it == ':' } > 1 -> hostAndPort
            else -> hostAndPort.substringBefore(':')
        }

        /**
         * Whether host is on the local network: localhost, a .local or
         * single-label name, or a private, loopback, or link-local address.
         */
        fun isLocal(host: String): Boolean {
            val name = host.lowercase().trim('[', ']')
            if (name == "localhost" || name.endsWith(".local") || name.endsWith(".localhost")) return true
            val parts = name.split(".")
            val octets = parts.mapNotNull { it.toIntOrNull() }
            if (parts.size == 4 && octets.size == 4) {
                val (a, b) = octets
                return when {
                    a == 10 || a == 127 -> true
                    a == 192 && b == 168 -> true
                    a == 169 && b == 254 -> true
                    a == 172 && b in 16..31 -> true
                    // Carrier-grade NAT, as Tailscale uses.
                    a == 100 && b in 64..127 -> true
                    else -> false
                }
            }
            if (name.contains(":")) {
                return name == "::1" || name.startsWith("fe80:") || name.startsWith("fc") || name.startsWith("fd")
            }
            // A name with no dots, such as "nas", only resolves on the LAN.
            return !name.contains(".")
        }
    }
}
