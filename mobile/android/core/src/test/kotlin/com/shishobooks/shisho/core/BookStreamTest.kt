package com.shishobooks.shisho.core

import java.io.File
import java.io.InputStream
import java.io.RandomAccessFile
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals

/**
 * WebView answers a request with a Range header from the stream the app
 * gives it by skipping to the range's start itself, then reading to the
 * stream's end (AndroidStreamReaderURLLoader). The book's stream has to
 * read as the whole file up to the range's end for that to land on the
 * bytes asked for.
 */
class BookStreamTest {
    private val book = ByteArray(700_000) { (it * 31 + it / 251).toByte() }

    @Test
    fun aRangeFromTheStart() {
        assertContentEquals(book.copyOfRange(0, 262_144), served(ByteRange(0, 262_144)))
    }

    @Test
    fun aRangePastTheFirstBlock() {
        assertContentEquals(book.copyOfRange(262_144, 384_718), served(ByteRange(262_144, 384_718)))
    }

    @Test
    fun aSmallRangeNearTheStart() {
        assertContentEquals(book.copyOfRange(100, 140), served(ByteRange(100, 140)))
    }

    @Test
    fun theLastBytes() {
        assertContentEquals(book.copyOfRange(699_990, 700_000), served(ByteRange(699_990, 700_000)))
    }

    /**
     * Before WebView skips, what's available is unknown: it would check the
     * range against it, and a book past 2 GB doesn't fit the Int it reads.
     */
    @Test
    fun nothingIsAvailableBeforeTheRangeStarts() {
        file().use { channel ->
            assertEquals(0, BookStream(channel.channel, ByteRange(1000, 2000)).available())
        }
    }

    @Test
    fun whatIsLeftIsAvailableOnceReading() {
        file().use { channel ->
            val stream = BookStream(channel.channel, ByteRange(1000, 2000))
            stream.skip(1000)
            assertEquals(1000, stream.available())
            stream.read(ByteArray(100))
            assertEquals(900, stream.available())
        }
    }

    private fun file(): RandomAccessFile {
        val file = File.createTempFile("book", ".azw3").apply { deleteOnExit() }
        file.writeBytes(book)
        return RandomAccessFile(file, "r")
    }

    /** What WebView reads for range from the stream, as it does it. */
    private fun served(range: ByteRange): ByteArray = file().use { file ->
        val stream: InputStream = BookStream(file.channel, range)
        // InputStreamReader::VerifyRequestedRange: a size it knows bounds the range.
        val available = stream.available()
        val last = if (available > 0) minOf(range.end - 1, available.toLong() - 1) else range.end - 1
        // InputStreamReader::SkipToRequestedRange.
        var toSkip = range.start
        while (toSkip > 0) {
            val skipped = stream.skip(toSkip)
            check(skipped > 0) { "range not satisfiable" }
            toSkip -= skipped
        }
        // Then reads to the stream's end, in reads sized by available().
        val out = java.io.ByteArrayOutputStream()
        while (true) {
            val size = stream.available().takeIf { it > 1 }?.coerceAtMost(65_536) ?: 2048
            val buffer = ByteArray(size)
            val n = stream.read(buffer, 0, size)
            if (n < 0) break
            out.write(buffer, 0, n)
        }
        out.toByteArray().also { check(available <= 0 || it.size.toLong() == last - range.start + 1) }
    }
}
