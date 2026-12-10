package com.shishobooks.shisho.core

import java.io.ByteArrayOutputStream
import java.util.zip.Deflater
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** A CBZ's archive read where it lies (#927, as #921 on iOS): only the entries a page needs, in the server's order. */
class ZipArchiveTest {
    @Test
    fun storedAndDeflatedEntriesRead() {
        val text = "Shisho ".repeat(500).toByteArray()
        val archive = ZipArchive(ZipBytes.of(zip(listOf(Entry("a.txt", text, false), Entry("dir/b.txt", text, true)))))
        assertEquals(listOf("a.txt", "dir/b.txt"), archive.entries.map { it.name })
        val (stored, deflated) = archive.entries(listOf("a.txt", "dir/b.txt"))
        assertContentEquals(text, archive.bytes(stored!!))
        assertTrue(deflated!!.compressedSize < text.size)
        assertContentEquals(text, archive.bytes(deflated))
        assertContentEquals(text.copyOf(10), archive.prefix(deflated, 10))
        assertContentEquals(text.copyOf(10), archive.prefix(stored, 10))
    }

    /** A damaged archive throws rather than reading past its end. */
    @Test
    fun aDamagedArchiveThrows() {
        assertFailsWith<ZipArchive.Failure> { ZipArchive(ZipBytes.of("not a zip at all, not even close to one".toByteArray())) }
        val whole = zip(listOf(Entry("a.png", ByteArray(64) { it.toByte() }, false)))
        val entry = ZipArchive(ZipBytes.of(whole)).entries.single()
        // The same directory over a file cut short.
        val cut = whole.copyOfRange(0, 20) + whole.copyOfRange(whole.size - 22 - 46 - 5, whole.size)
        assertFailsWith<ZipArchive.Failure> { ZipArchive(ZipBytes.of(cut)).bytes(entry) }
    }

    /** Two entries with one name are two pages, taken in the archive's order, as the server counts them; a name it lacks is null. */
    @Test
    fun namesTakeTheirEntriesInOrder() {
        val archive = ZipArchive(ZipBytes.of(zip(listOf(Entry("page.png", byteArrayOf(1), false), Entry("page.png", byteArrayOf(2), false)))))
        val found = archive.entries(listOf("page.png", "page.png", "page.png", "other.png"))
        assertEquals(listOf(byteArrayOf(1).toList(), byteArrayOf(2).toList()), found.take(2).map { archive.bytes(it!!).toList() })
        assertNull(found[2])
        assertNull(found[3])
    }

    /**
     * Names that aren't UTF-8, as from a tool writing Shift-JIS, reach the
     * app as the server's JSON writes them: each byte of a bad sequence its
     * own replacement character. The archive's own names are read the same
     * way, so the pages still match.
     */
    @Test
    fun namesThatArentUtf8MatchTheServersList() {
        val archive = ZipArchive(
            ZipBytes.of(
                zip(
                    listOf(
                        Entry(byteArrayOf(0xE1.toByte(), 0x80.toByte()) + "a.png".toByteArray(), byteArrayOf(1), false),
                        Entry(byteArrayOf(0x83.toByte()) + "b.png".toByteArray(), byteArrayOf(2), false),
                    ),
                ),
            ),
        )
        assertEquals(listOf("��a.png", "�b.png"), archive.entries.map { it.name })
        assertEquals("é", ZipArchive.name("é".toByteArray()))
        // An overlong encoding is two bad bytes, as Go reads it.
        assertEquals("��", ZipArchive.name(byteArrayOf(0xC0.toByte(), 0x80.toByte())))
        assertEquals("😀", ZipArchive.name("😀".toByteArray()))
    }

    /** An entry too large to be a page is damaged, rather than read into memory. */
    @Test
    fun anEntryClaimingToBeHugeIsDamaged() {
        val archive = ZipArchive(ZipBytes.of(zip(listOf(Entry("a.png", byteArrayOf(1, 2, 3), true)))), largestEntry = 2)
        assertFailsWith<ZipArchive.Failure> { archive.bytes(archive.entries.single()) }
    }

    class Entry(val name: ByteArray, val data: ByteArray, val deflate: Boolean) {
        constructor(name: String, data: ByteArray, deflate: Boolean) : this(name.toByteArray(), data, deflate)
    }

    companion object {
        /** A zip of entries, each stored or deflated, written by hand so two can share a name or have names that aren't UTF-8. */
        fun zip(entries: List<Entry>): ByteArray {
            val body = ByteArrayOutputStream()
            val directory = ByteArrayOutputStream()
            fun ByteArrayOutputStream.u16(value: Int) = apply { write(value and 0xFF); write((value shr 8) and 0xFF) }
            fun ByteArrayOutputStream.u32(value: Int) = apply { u16(value and 0xFFFF); u16((value ushr 16) and 0xFFFF) }
            for (entry in entries) {
                val stored = if (entry.deflate) deflated(entry.data) else entry.data
                val method = if (entry.deflate) 8 else 0
                val offset = body.size()
                body.u32(0x04034B50).u16(20).u16(0x0800).u16(method).u16(0).u16(0)
                    .u32(0).u32(stored.size).u32(entry.data.size).u16(entry.name.size).u16(0)
                body.write(entry.name)
                body.write(stored)
                directory.u32(0x02014B50).u16(20).u16(20).u16(0x0800).u16(method).u16(0).u16(0)
                    .u32(0).u32(stored.size).u32(entry.data.size).u16(entry.name.size).u16(0).u16(0)
                    .u16(0).u16(0).u32(0).u32(offset)
                directory.write(entry.name)
            }
            val end = ByteArrayOutputStream()
            end.u32(0x06054B50).u16(0).u16(0).u16(entries.size).u16(entries.size).u32(directory.size()).u32(body.size()).u16(0)
            return body.toByteArray() + directory.toByteArray() + end.toByteArray()
        }

        private fun deflated(data: ByteArray): ByteArray {
            val deflater = Deflater(Deflater.DEFAULT_COMPRESSION, true)
            deflater.setInput(data)
            deflater.finish()
            val out = ByteArrayOutputStream()
            val buffer = ByteArray(4096)
            while (!deflater.finished()) out.write(buffer, 0, deflater.deflate(buffer))
            deflater.end()
            return out.toByteArray()
        }
    }
}
