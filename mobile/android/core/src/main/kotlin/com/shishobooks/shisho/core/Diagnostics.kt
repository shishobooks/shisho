package com.shishobooks.shisho.core

import java.io.File
import java.io.IOException
import java.time.Instant
import java.time.temporal.ChronoUnit

/**
 * A rolling log on the device of what the app can't show the user: sync
 * results and the versions on both sides. There's no crash reporting
 * service; the user exports this and reads it before sending it anywhere.
 *
 * Lines name Books and Files by id, never by title, and the export removes
 * server addresses and credentials, so a log is safe to share. Titles go
 * into an export only when the user includes them.
 */
class Diagnostics(folder: File) {
    enum class Category { App, Sync, Player, Reader, Downloads }

    private val file = File(folder, "log.txt")
    private val lock = Any()

    fun log(category: Category, message: String, at: Instant = Instant.now()) = synchronized(lock) {
        try {
            file.parentFile?.mkdirs()
            file.appendText("${at.truncatedTo(ChronoUnit.SECONDS)} [${category.name.lowercase()}] $message\n")
            trimIfNeeded()
        } catch (_: IOException) {
            // A log that can't be written isn't worth failing anything over.
        }
    }

    /** The whole log as it is. */
    fun contents(): String = synchronized(lock) {
        try {
            file.readText()
        } catch (_: IOException) {
            ""
        }
    }

    fun clear() = synchronized(lock) {
        file.delete()
        Unit
    }

    private fun trimIfNeeded() {
        if (file.length() <= MAX_BYTES) return
        val text = file.readText()
        file.writeText(text.substring(text.length / 2).substringAfter('\n'))
    }

    /** What the export says about one account, without its address or user. */
    data class AccountSummary(
        val serverVersion: String,
        val capabilities: List<String>,
        /** The changes in its journal not yet taken in by the server. */
        val pendingEvents: Int,
        /** Its Server Addresses, in order, listed by place and kind only. */
        val addresses: List<String> = emptyList(),
        /** It's the account showing, whose address in use is known. */
        val showing: Boolean = false,
        /** The address it uses now, or null with none answering. */
        val addressInUse: String? = null,
        /** The app protocol it speaks to its server (ADR 0037). */
        val appProtocol: Int = AppProtocol.FIRST,
    ) {
        /** Its addresses as the export lists them, with no address in it: "address 1 (local), address 2 (internet), in use: address 2". */
        val addressesLine: String?
            get() {
                if (addresses.isEmpty()) return null
                val listed = addresses.mapIndexed { index, address ->
                    "address ${index + 1} (${if (ServerAddresses.isLocal(address)) "local" else "internet"})"
                }.joinToString(", ")
                if (!showing) return listed
                val inUse = addresses.indexOf(addressInUse).takeIf { it >= 0 }?.let { "address ${it + 1}" } ?: "none answering"
                return "$listed, in use: $inUse"
            }
    }

    /**
     * The export as text: versions, then the log, with server addresses and
     * credentials removed. titles, when given, names the Books and Files the
     * log mentions by id.
     */
    fun export(
        accounts: List<AccountSummary>, servers: List<String>, titles: Map<String, String>?, appVersion: String, device: String, system: String,
    ): String {
        val text = buildString {
            append("Shisho app diagnostics\n")
            append("Exported: ${Instant.now().truncatedTo(ChronoUnit.SECONDS)}\n")
            append("App: $appVersion, protocols ${AppProtocol.SUPPORTED.first} to ${AppProtocol.SUPPORTED.last}\n")
            append("Device: $device, $system\n")
            accounts.forEachIndexed { index, account ->
                // A protocol's baseline features aren't listed, so a server
                // with nothing beyond it lists none.
                val capabilities = account.capabilities.ifEmpty { listOf("none beyond the protocol's") }.joinToString(", ")
                append(
                    "Account ${index + 1}: server ${account.serverVersion}, protocol ${account.appProtocol}, " +
                        "capabilities: $capabilities, changes waiting to sync: ${account.pendingEvents}" +
                        (account.addressesLine?.let { ", addresses: $it" } ?: "") + "\n",
                )
            }
            append("\nLog\n\n").append(contents())
            if (!titles.isNullOrEmpty()) {
                append("\nTitles\n\n")
                titles.toSortedMap().forEach { (id, title) -> append("$id: $title\n") }
            }
        }
        return redact(text, servers)
    }

    /** The Books and Files the log names by id, as "book 3" and "file 12". */
    fun mentioned(): Mentioned {
        val text = contents()
        fun ids(word: String) = Regex("\\b$word (\\d+)\\b").findAll(text).mapNotNull { it.groupValues[1].toLongOrNull() }.toSet()
        return Mentioned(ids("book"), ids("file"))
    }

    data class Mentioned(val books: Set<Long>, val files: Set<Long>)

    companion object {
        /** The log is trimmed to its newer half once it passes this size. */
        const val MAX_BYTES = 512 * 1024

        private val redactions = listOf(
            Regex("(?i)bearer\\s+[A-Za-z0-9._~+/=-]+") to "Bearer <credential>",
            Regex("[A-Za-z][A-Za-z0-9+.-]*://[^\\s\"'<>)]+") to "<address>",
            Regex("\\b\\d{1,3}(\\.\\d{1,3}){3}(:\\d+)?\\b") to "<address>",
            Regex("(?i)\\b[0-9a-f]{1,4}(:[0-9a-f]{0,4}){4,7}\\b") to "<address>",
            // Compressed IPv6, such as fe80::1; a clock time never has "::".
            Regex("(?i)(?<![\\w:])(?:[0-9a-f]{1,4}:){1,6}:(?:[0-9a-f]{1,4}(?::[0-9a-f]{1,4})*)?(?![\\w:])") to "<address>",
        )

        /**
         * text with every server address, any other URL or IP address, and
         * any credential replaced.
         */
        fun redact(text: String, servers: List<String>): String {
            var out = text
            for (server in servers) {
                val host = server.substringAfter("://").substringBefore('/').let { if (it.startsWith("[")) it.substringBefore(']') + "]" else it.substringBefore(':') }
                for (known in listOf(server, host)) if (known.isNotEmpty()) out = out.replace(known, "<server>")
            }
            for ((pattern, replacement) in redactions) out = pattern.replace(out, replacement)
            return out
        }
    }
}

/** An error as the log names it. */
fun describe(error: Throwable): String = when (error) {
    is ApiError -> error.toString()
    else -> "${error.javaClass.simpleName}: ${error.message}"
}

/** The Books and Files named by id, for a diagnostics export that includes titles. */
fun titles(db: Db, books: Set<Long>, files: Set<Long>): Map<String, String> = buildMap {
    db.query("SELECT id, title FROM books WHERE id IN (${idList(books)})") { put("book ${it.long("id")}", it.string("title")) }
    db.query("SELECT f.id, b.title FROM book_files f JOIN books b ON b.id = f.book_id WHERE f.id IN (${idList(files)})") {
        put("file ${it.long("id")}", it.string("title"))
    }
}
