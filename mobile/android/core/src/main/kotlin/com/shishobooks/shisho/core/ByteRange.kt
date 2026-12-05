package com.shishobooks.shisho.core

/**
 * A single range from an HTTP Range header, as the reader's page asks for
 * part of the book: from start up to, not including, end.
 */
data class ByteRange(val start: Long, val end: Long) {
    val length: Long get() = end - start

    /** The Content-Range a 206 carrying this part of a file of size bytes says. */
    fun contentRange(size: Long): String = "bytes $start-${end - 1}/$size"

    companion object {
        /**
         * The bytes header asks for of a file of size bytes, or null for one
         * that can't be served: none, several, or one past the end.
         */
        fun parse(header: String?, size: Long): ByteRange? {
            if (header == null || !header.startsWith("bytes=") || size <= 0) return null
            val spec = header.removePrefix("bytes=")
            val dash = spec.indexOf('-')
            if (spec.contains(',') || dash < 0) return null
            val first = spec.substring(0, dash)
            val last = spec.substring(dash + 1)
            if (first.isEmpty()) {
                val count = last.toLongOrNull()?.takeIf { it > 0 } ?: return null
                return ByteRange(maxOf(0, size - count), size)
            }
            val start = first.toLongOrNull()?.takeIf { it < size } ?: return null
            if (last.isEmpty()) return ByteRange(start, size)
            val end = last.toLongOrNull()?.takeIf { it >= start } ?: return null
            return ByteRange(start, minOf(size, end + 1))
        }
    }
}
