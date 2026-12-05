package com.shishobooks.shisho.core

import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.channels.FileChannel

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

/**
 * The book up to the end of range, for WebView to serve range from. WebView
 * applies a request's Range header itself: it skips the stream to the
 * range's start, then reads to the stream's end (AndroidStreamReaderURLLoader).
 * So the stream starts at the file's start, and skipping moves a position
 * rather than reading. Reads are at a position, which several requests
 * share safely.
 */
class BookStream(private val channel: FileChannel, range: ByteRange) : InputStream() {
    private val end = range.end
    private val start = range.start
    private var position = 0L

    override fun skip(n: Long): Long {
        if (n <= 0) return 0
        val skipped = minOf(n, end - position).coerceAtLeast(0)
        position += skipped
        return skipped
    }

    /**
     * Nothing until WebView has skipped to the range: it checks the range
     * against what's available, as if that were the whole file, and an Int
     * can't hold a book past 2 GB.
     */
    override fun available(): Int = if (position < start) 0 else (end - position).coerceAtMost(Int.MAX_VALUE.toLong()).toInt()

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
