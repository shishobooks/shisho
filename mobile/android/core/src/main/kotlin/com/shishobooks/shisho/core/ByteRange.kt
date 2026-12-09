package com.shishobooks.shisho.core

import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.channels.FileChannel

/**
 * A single range, in an HTTP Range header's form, as the reader's page
 * asks for part of the book: from start up to, not including, end.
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
            // Up to the last byte before adding one, so the largest end can't overflow.
            return ByteRange(start, minOf(size - 1, end) + 1)
        }
    }
}

/**
 * The part of the book in range, for WebView to serve. The page names the
 * part in the URL rather than a Range header (bookfile.js), so WebView
 * reads the stream as it is. Reads are at a position, which several
 * requests share safely.
 */
class BookStream(private val channel: FileChannel, range: ByteRange) : InputStream() {
    private val end = range.end
    private var position = range.start

    override fun skip(n: Long): Long {
        if (n <= 0) return 0
        val skipped = minOf(n, end - position).coerceAtLeast(0)
        position += skipped
        return skipped
    }

    /** What's left of the part, at most what an Int holds. */
    override fun available(): Int = (end - position).coerceIn(0, Int.MAX_VALUE.toLong()).toInt()

    override fun read(): Int {
        val one = ByteArray(1)
        return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xFF
    }

    override fun read(buffer: ByteArray, offset: Int, count: Int): Int {
        if (count == 0) return 0
        if (position >= end) return -1
        val read = channel.read(ByteBuffer.wrap(buffer, offset, minOf(count.toLong(), end - position).toInt()), position)
        if (read < 0) return -1
        position += read
        return read
    }
}
