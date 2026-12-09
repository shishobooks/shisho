package com.shishobooks.shisho.core

import java.io.File
import java.io.IOException
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import java.util.zip.DataFormatException
import java.util.zip.Inflater

/** Where an archive's bytes are read from: a file on the device, or bytes in memory in the tests. Reads may come from any thread at once. */
interface ZipBytes : AutoCloseable {
    val size: Long

    /** length bytes from position, or fewer at the end. */
    fun read(position: Long, length: Int): ByteArray

    override fun close() {}

    companion object {
        fun of(bytes: ByteArray): ZipBytes = object : ZipBytes {
            override val size = bytes.size.toLong()

            override fun read(position: Long, length: Int): ByteArray {
                if (position < 0 || position > size) return ByteArray(0)
                return bytes.copyOfRange(position.toInt(), minOf(bytes.size, position.toInt() + length))
            }
        }

        /**
         * The file, opened once: a Download replaced while it's open, as a
         * sync bringing a new version, leaves the reader reading the copy it
         * opened. Positional reads, so threads decoding pages at once never
         * move each other's place.
         */
        fun of(file: File): ZipBytes {
            val channel = RandomAccessFile(file, "r").channel
            return ChannelBytes(channel)
        }
    }
}

private class ChannelBytes(private val channel: FileChannel) : ZipBytes {
    override val size: Long = channel.size()

    override fun read(position: Long, length: Int): ByteArray {
        val buffer = ByteBuffer.allocate(length)
        var at = position
        while (buffer.hasRemaining()) {
            val read = channel.read(buffer, at)
            if (read <= 0) break
            at += read
        }
        return if (buffer.position() == length) buffer.array() else buffer.array().copyOf(buffer.position())
    }

    override fun close() = channel.close()
}

/**
 * A zip archive read where it lies on the device, for a CBZ's pages: only
 * the central directory is read up front, and an entry's bytes only when its
 * page is decoded. As the iOS app's ZipArchive.
 *
 * Only what a CBZ needs: stored and deflated entries, and zip64 for archives
 * past 4 GB. Every offset is checked against the file, so a damaged archive
 * throws rather than reads out of bounds.
 */
class ZipArchive(private val source: ZipBytes, private val largestEntry: Int = LARGEST_ENTRY) : AutoCloseable {
    data class Entry(
        val name: String,
        val method: Int,
        val compressedSize: Long,
        val uncompressedSize: Long,
        val localHeaderOffset: Long,
        val encrypted: Boolean,
    )

    class Failure(message: String) : IOException(message)

    /** The entries in the central directory's order. Two can share a name, as the server keeps them. */
    val entries: List<Entry> = directory()

    override fun close() = source.close()

    /**
     * The entries named names, in the order given. A name the archive holds
     * more than once takes its entries in the archive's order, one for each
     * time it's given, so two pages with one name are still two pages, as
     * the server counts them. A name it lacks, or has run out of, is null.
     * Names are compared by their bytes, as the server compares them.
     */
    fun entries(names: List<String>): List<Entry?> {
        val byName = entries.groupBy { it.name.toByteArray().toList() }
        val used = mutableMapOf<List<Byte>, Int>()
        return names.map { name ->
            val key = name.toByteArray().toList()
            val index = used[key] ?: 0
            used[key] = index + 1
            byName[key]?.getOrNull(index)
        }
    }

    /** The entry's bytes, inflated when they're deflated. */
    fun bytes(entry: Entry): ByteArray {
        if (entry.uncompressedSize > largestEntry || entry.compressedSize > largestEntry) throw Failure("${entry.name} is too large")
        val compressed = contents(entry)
        return when (entry.method) {
            STORED -> compressed
            DEFLATED -> inflate(entry, compressed, entry.uncompressedSize.toInt())
            else -> throw Failure("${entry.name} is compressed with method ${entry.method}")
        }
    }

    /** Up to limit bytes from the entry's start, which is all an image's header needs: its size is read without inflating the whole page. */
    fun prefix(entry: Entry, limit: Int): ByteArray = when (entry.method) {
        STORED -> {
            val start = start(entry)
            source.read(start, minOf(limit.toLong(), entry.compressedSize).toInt())
        }
        DEFLATED -> {
            val wanted = minOf(limit.toLong(), entry.uncompressedSize).toInt()
            if (wanted == 0) {
                ByteArray(0)
            } else {
                // Enough of the deflated bytes for the prefix, read in
                // pieces until it inflates that far.
                val start = start(entry)
                val inflater = Inflater(true)
                try {
                    val out = ByteArray(wanted)
                    var produced = 0
                    var read = 0L
                    while (produced < wanted && read < entry.compressedSize) {
                        if (inflater.needsInput()) {
                            val piece = source.read(start + read, minOf(CHUNK.toLong(), entry.compressedSize - read).toInt())
                            if (piece.isEmpty()) break
                            read += piece.size
                            inflater.setInput(piece)
                        }
                        val count = inflater.inflate(out, produced, wanted - produced)
                        produced += count
                        if (inflater.finished() || (count == 0 && inflater.needsDictionary())) break
                    }
                    out.copyOf(produced)
                } catch (error: DataFormatException) {
                    throw Failure("${entry.name} didn't inflate: ${error.message}")
                } finally {
                    inflater.end()
                }
            }
        }
        else -> throw Failure("${entry.name} is compressed with method ${entry.method}")
    }

    private fun inflate(entry: Entry, compressed: ByteArray, size: Int): ByteArray {
        if (size == 0) return ByteArray(0)
        val inflater = Inflater(true)
        try {
            inflater.setInput(compressed)
            val out = ByteArray(size)
            var produced = 0
            while (produced < size) {
                val count = inflater.inflate(out, produced, size - produced)
                if (count == 0 && (inflater.finished() || inflater.needsInput() || inflater.needsDictionary())) break
                produced += count
            }
            if (produced != size) throw Failure("${entry.name} didn't inflate")
            return out
        } catch (error: DataFormatException) {
            throw Failure("${entry.name} didn't inflate: ${error.message}")
        } finally {
            inflater.end()
        }
    }

    /** Where the entry's stored bytes start. */
    private fun start(entry: Entry): Long {
        if (entry.encrypted) throw Failure("${entry.name} is encrypted")
        val header = entry.localHeaderOffset
        if (u32(header) != LOCAL_HEADER) throw Failure("${entry.name} has no local header")
        val start = header + 30 + u16(header + 26) + u16(header + 28)
        if (start < 0 || entry.compressedSize < 0 || start > source.size || entry.compressedSize > source.size - start) {
            throw Failure("${entry.name} runs past the end of the archive")
        }
        return start
    }

    private fun contents(entry: Entry): ByteArray {
        val start = start(entry)
        val bytes = source.read(start, entry.compressedSize.toInt())
        if (bytes.size.toLong() != entry.compressedSize) throw Failure("${entry.name} runs past the end of the archive")
        return bytes
    }

    // The central directory

    private fun directory(): List<Entry> {
        val end = endOfDirectory()
        var count = u16(end + 10)
        var offset = u32(end + 16)
        // Values at their maximum say the real ones are in zip64's record.
        if (count == 0xFFFFL || offset == 0xFFFFFFFFL) {
            val locator = end - 20
            if (locator >= 0 && u32(locator) == 0x07064B50L) {
                val record = u64(locator + 8)
                if (u32(record) != 0x06064B50L) throw Failure("no zip64 end of directory")
                count = u64(record + 32)
                offset = u64(record + 48)
            }
        }
        if (offset < 0 || offset > source.size) throw Failure("the central directory is past the end")
        // The whole directory at once: one read rather than one per field.
        val directory = Reader(source.read(offset, (source.size - offset).toInt().coerceAtLeast(0)), offset)
        val entries = ArrayList<Entry>(minOf(count, 100_000L).toInt())
        var position = offset
        repeat(count.toInt()) {
            if (directory.u32(position) != 0x02014B50L) throw Failure("the central directory ends early")
            val flags = directory.u16(position + 8)
            val method = directory.u16(position + 10)
            var compressed = directory.u32(position + 20)
            var uncompressed = directory.u32(position + 24)
            val nameLength = directory.u16(position + 28)
            val extraLength = directory.u16(position + 30)
            val commentLength = directory.u16(position + 32)
            var local = directory.u32(position + 42)
            val rawName = directory.bytes(position + 46, nameLength.toInt())
            // zip64's sizes and offset, for those at their maximum, in order.
            if (uncompressed == 0xFFFFFFFFL || compressed == 0xFFFFFFFFL || local == 0xFFFFFFFFL) {
                var extra = position + 46 + nameLength
                val extraEnd = extra + extraLength
                while (extra + 4 <= extraEnd) {
                    val id = directory.u16(extra)
                    val size = directory.u16(extra + 2)
                    if (id == 0x0001L) {
                        var field = extra + 4
                        if (uncompressed == 0xFFFFFFFFL) uncompressed = directory.u64(field).also { field += 8 }
                        if (compressed == 0xFFFFFFFFL) compressed = directory.u64(field).also { field += 8 }
                        if (local == 0xFFFFFFFFL) local = directory.u64(field)
                        break
                    }
                    extra += 4 + size
                }
            }
            entries += Entry(name(rawName), method.toInt(), compressed, uncompressed, local, flags and 1L != 0L)
            position += 46 + nameLength + extraLength + commentLength
        }
        return entries
    }

    /** The end of central directory record, searched for back from the end past the longest comment it can have. */
    private fun endOfDirectory(): Long {
        val size = source.size
        if (size < 22) throw Failure("not a zip")
        val earliest = maxOf(0L, size - 22 - 0xFFFF)
        val tail = Reader(source.read(earliest, (size - earliest).toInt()), earliest)
        var position = size - 22
        while (position >= earliest) {
            if (tail.u32(position) == 0x06054B50L) return position
            position -= 1
        }
        throw Failure("not a zip")
    }

    private fun u16(offset: Long): Long = Reader(source.read(offset, 2), offset).u16(offset)

    private fun u32(offset: Long): Long = Reader(source.read(offset, 4), offset).u32(offset)

    private fun u64(offset: Long): Long = Reader(source.read(offset, 8), offset).u64(offset)

    /** Little-endian reads from bytes that start at base in the archive, each checked against their end. */
    private class Reader(private val data: ByteArray, private val base: Long) {
        private fun at(offset: Long, length: Int): Int {
            val index = offset - base
            if (index < 0 || length < 0 || index > data.size - length) throw Failure("an offset is past the end")
            return index.toInt()
        }

        fun u16(offset: Long): Long {
            val i = at(offset, 2)
            return ((data[i].toLong() and 0xFF) or ((data[i + 1].toLong() and 0xFF) shl 8))
        }

        fun u32(offset: Long): Long = u16(offset) or (u16(offset + 2) shl 16)

        fun u64(offset: Long): Long {
            val value = u32(offset) or (u32(offset + 4) shl 32)
            if (value < 0) throw Failure("an offset is past the end")
            return value
        }

        fun bytes(offset: Long, length: Int): ByteArray {
            val i = at(offset, length)
            return data.copyOfRange(i, i + length)
        }
    }

    companion object {
        private const val STORED = 0
        private const val DEFLATED = 8
        private const val LOCAL_HEADER = 0x04034B50L
        private const val CHUNK = 16 * 1024

        /**
         * The largest entry read in one piece, past which an entry is treated
         * as damaged: no page image comes near it, and a page's bytes are held
         * in memory while it decodes, two pages at a time in a spread.
         */
        const val LARGEST_ENTRY = 128 * 1024 * 1024

        /**
         * An entry's name as the server's page list spells it. The server sends
         * the name's bytes through Go's JSON encoder, which keeps valid UTF-8 and
         * writes each byte of an invalid sequence, as in a name a tool wrote in
         * Shift-JIS, as its own U+FFFD. Java's own decoding can write one U+FFFD
         * for a whole invalid sequence, so the names wouldn't match.
         */
        fun name(bytes: ByteArray): String {
            val out = StringBuilder(bytes.size)
            var index = 0
            while (index < bytes.size) {
                val lead = bytes[index].toInt() and 0xFF
                if (lead < 0x80) {
                    out.append(lead.toChar())
                    index += 1
                    continue
                }
                // The sequence's length and its smallest value, past overlong
                // encodings, as Go's utf8.DecodeRune checks.
                val (length, least, start) = when (lead) {
                    in 0xC2..0xDF -> Triple(2, 0x80, lead and 0x1F)
                    in 0xE0..0xEF -> Triple(3, 0x800, lead and 0x0F)
                    in 0xF0..0xF4 -> Triple(4, 0x10000, lead and 0x07)
                    else -> Triple(0, 0, 0)
                }
                var value = start
                var valid = length > 0 && index + length <= bytes.size
                if (valid) {
                    for (next in index + 1 until index + length) {
                        val byte = bytes[next].toInt() and 0xFF
                        if (byte and 0xC0 != 0x80) {
                            valid = false
                            break
                        }
                        value = (value shl 6) or (byte and 0x3F)
                    }
                }
                if (valid && value >= least && value <= 0x10FFFF && value !in 0xD800..0xDFFF) {
                    out.appendCodePoint(value)
                    index += length
                } else {
                    out.append('�')
                    index += 1
                }
            }
            return out.toString()
        }
    }
}
