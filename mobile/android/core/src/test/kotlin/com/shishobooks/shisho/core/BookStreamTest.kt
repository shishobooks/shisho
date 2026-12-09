package com.shishobooks.shisho.core

import java.io.File
import java.io.InputStream
import java.io.RandomAccessFile
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals

/**
 * The book's stream for a part the page asked for (bookfile.js) holds just
 * that part: the page names it in the URL, not a Range header, so WebView
 * reads the stream as it is.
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

    @Test
    fun whatIsLeftOfThePartIsAvailable() {
        file().use { channel ->
            val stream = BookStream(channel.channel, ByteRange(1000, 2000))
            assertEquals(1000, stream.available())
            stream.read(ByteArray(100))
            assertEquals(900, stream.available())
            assertEquals(400, stream.skip(400))
            assertEquals(500, stream.available())
        }
    }

    private fun file(): RandomAccessFile {
        val file = File.createTempFile("book", ".azw3").apply { deleteOnExit() }
        file.writeBytes(book)
        return RandomAccessFile(file, "r")
    }

    /** What WebView reads from the stream: all of it, in reads sized by available(). */
    private fun served(range: ByteRange): ByteArray = file().use { file ->
        val stream: InputStream = BookStream(file.channel, range)
        val out = java.io.ByteArrayOutputStream()
        while (true) {
            val size = stream.available().takeIf { it > 1 }?.coerceAtMost(65_536) ?: 2048
            val buffer = ByteArray(size)
            val n = stream.read(buffer, 0, size)
            if (n < 0) break
            out.write(buffer, 0, n)
        }
        out.toByteArray()
    }
}
