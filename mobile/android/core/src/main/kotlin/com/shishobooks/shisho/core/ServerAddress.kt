package com.shishobooks.shisho.core

import java.text.BreakIterator
import okhttp3.HttpUrl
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

/**
 * The rules for an account's Server Addresses: the addresses it reaches its
 * server at, in order of preference, of which it uses the most preferred one
 * that answers as the same server.
 */
object ServerAddresses {
    /** How an address answered a check of `/mobile/server`. */
    enum class Answer {
        /** As the account's server. */
        Same,

        /** As another Shisho server. */
        Other,

        /** Not at all, or not as Shisho. */
        None,
    }

    /** Which address to use after a check. */
    sealed interface Choice {
        data class Use(val address: String) : Choice

        /**
         * None answered as the account's server. replaced says another server
         * answered where the account's must have been set up again.
         */
        data class None(val replaced: Boolean) : Choice
    }

    /** What adding an address does, by how it answered. */
    enum class Adding {
        Saved,

        /** Kept, to use whenever it answers. */
        SavedUnreachable,

        /** It's another server's. */
        Refused,
    }

    /**
     * How an address that answered with instance answered for an account
     * made on account: any instance counts for an account from before
     * servers had one.
     */
    fun answer(instance: String?, account: String): Answer = when {
        instance.isNullOrEmpty() -> Answer.None
        account.isEmpty() || instance == account -> Answer.Same
        else -> Answer.Other
    }

    /**
     * Whether a sync that couldn't reach the address in use as it started
     * goes again at once: another address took over while it failed, which
     * the check after an unreachable failure can finish before the failure is
     * recorded.
     */
    fun syncAgain(failedAt: String?, inUse: String?): Boolean = inUse != null && inUse != failedAt

    /**
     * Whether a stream that failed while playing from failedPlayingAt plays
     * on, from where it was: another address took over since.
     */
    fun playAgain(failedPlayingAt: String?, inUse: String?): Boolean =
        failedPlayingAt != null && inUse != null && inUse != failedPlayingAt

    /**
     * Whether a paused stream loaded from loadedFrom loads again before it
     * plays: another address took over since, as after a switch while it
     * was paused, and the old one may not answer for the rest.
     */
    fun loadAgain(loadedFrom: String?, inUse: String?): Boolean =
        loadedFrom != null && inUse != null && inUse != loadedFrom

    /**
     * The most preferred address that answered as the account's server. With
     * none, another server at an address on the internet means the account's
     * was set up again from scratch.
     */
    fun choose(addresses: List<String>, answers: Map<String, Answer>): Choice {
        addresses.firstOrNull { answers[it] == Answer.Same }?.let { return Choice.Use(it) }
        return Choice.None(replaced = addresses.any { answers[it] == Answer.Other && replacedAt(it, addresses) })
    }

    /**
     * Whether another server answering at address means the account's server
     * was set up again. At a local address it's only skipped, since that can
     * be someone else's server on someone else's network, unless every
     * address is local, as an account with one home address has always been
     * told.
     */
    fun replacedAt(address: String, addresses: List<String>): Boolean = !isLocal(address) || addresses.all(::isLocal)

    /**
     * Whether answers so far settle the choice: one answered as the server
     * with every address before it heard from, or every address heard from.
     * Once waitedForPreferred, the addresses before one that answered as the
     * server have had their time, and it's used without them.
     */
    fun settled(addresses: List<String>, answers: Map<String, Answer>, waitedForPreferred: Boolean = false): Boolean {
        if (waitedForPreferred && answers.values.any { it == Answer.Same }) return true
        for (address in addresses) {
            val answer = answers[address] ?: return false
            if (answer == Answer.Same) return true
        }
        return true
    }

    fun adding(answer: Answer): Adding = when (answer) {
        Answer.Same -> Adding.Saved
        Answer.Other -> Adding.Refused
        Answer.None -> Adding.SavedUnreachable
    }

    /** addresses with the one at index moved by offset places, as far as the list goes. */
    fun moved(addresses: List<String>, from: Int, by: Int): List<String> {
        val target = (from + by).coerceIn(0, (addresses.size - 1).coerceAtLeast(0))
        if (from !in addresses.indices || target == from) return addresses
        return addresses.toMutableList().apply { add(target, removeAt(from)) }
    }

    /**
     * The account as named by its server: its first address on the
     * internet, or its first, with the port unless it's the scheme's default.
     */
    fun name(addresses: List<String>): String {
        val address = addresses.firstOrNull { !isLocal(it) } ?: addresses.firstOrNull() ?: return ""
        return display(address)
    }

    /**
     * A name for text that wraps: it can break after a dot and before its
     * port, rather than partway through a word when it doesn't fit a line.
     */
    fun wrapping(name: String): String = name.replace(".", ".\u200B").replace(":", "\u200B:")

    /**
     * An address for a row it may not fit on one line of: it can break
     * between any two characters, since a long host has no other place to,
     * so its lines fill rather than leaving the scheme on a line of its own.
     * Give its text the address itself as its semantics text, or TalkBack
     * reads it letter by letter and flows can't find it by its text.
     */
    fun breakingAnywhere(address: String): String {
        val characters = BreakIterator.getCharacterInstance().apply { setText(address) }
        return buildString {
            var start = characters.first()
            var end = characters.next()
            while (end != BreakIterator.DONE) {
                if (start > 0) append('\u200B')
                append(address, start, end)
                start = end
                end = characters.next()
            }
        }
    }

    /** An address's host, and its port unless it's the scheme's default. */
    fun display(address: String): String {
        val url = address.toHttpUrlOrNull() ?: return address
        val host = url.host.trim('[', ']')
        if (url.port == HttpUrl.defaultPort(url.scheme)) return host
        return (if (host.contains(':')) "[$host]" else host) + ":${url.port}"
    }

    /** Whether address is on the local network, as [ServerAddress.isLocal] decides by its host. */
    fun isLocal(address: String): Boolean = ServerAddress.isLocal(address.toHttpUrlOrNull()?.host ?: address)

    /** Whether address says whose server answers there on any network: one on the internet, or one with a certificate. */
    fun trusted(address: String): Boolean = !isLocal(address) || address.toHttpUrlOrNull()?.isHttps == true
}

/**
 * The address the Account sheet shows in use. A network change stops using a
 * plain HTTP home address until a check finds it answering again, which on
 * the same network it does at once, and a phone reports several changes as
 * it joins Wi-Fi. While the check after a change runs, the sheet keeps
 * showing the address it last used rather than flashing None answering, and
 * shows what the check found once it's done.
 */
class ShownAddress {
    var address: String? = null
        private set

    private var changes = 0

    /** The change whose check is running, or null with none. */
    private var settling: Int? = null

    /** The address in use changed to inUse. */
    fun inUse(inUse: String?) {
        if (inUse != null || settling == null) address = inUse
    }

    /** The device's network changed. Returns the change, to pass to [checked] once its check is done. */
    fun networkChanged(available: Boolean): Int {
        changes++
        settling = changes.takeIf { available }
        if (!available) address = null
        return changes
    }

    /** The check after change found inUse. */
    fun checked(change: Int, inUse: String?) {
        if (settling != change) return
        settling = null
        address = inUse
    }
}
