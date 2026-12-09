package com.shishobooks.shisho.core

import java.io.ByteArrayInputStream
import java.io.File
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** WOFF2 fonts are decoded once and kept, so a preview doesn't decode them again. */
class DecodedFontsTest {
    private val folder: File = Files.createTempDirectory("decoded").toFile()
    private val woff2 = javaClass.getResourceAsStream("/woff2/NotoSans-Subset-HmtxNoBearings.woff2")!!.use { it.readBytes() }
    private var opened = 0

    private fun DecodedFonts.decoded(name: String, version: String, bytes: ByteArray = woff2) = file(name, version) {
        opened += 1
        ByteArrayInputStream(bytes)
    }

    @Test
    fun decodesAFontOnceAndKeepsIt() {
        val fonts = DecodedFonts(folder)
        val first = assertNotNull(fonts.decoded("Libron-Regular", "1"))
        assertContentEquals("\u0000\u0001\u0000\u0000".toByteArray(Charsets.ISO_8859_1), first.readBytes().copyOf(4))
        // Another run of the app finds it kept.
        assertEquals(first, DecodedFonts(folder).decoded("Libron-Regular", "1"))
        assertEquals(1, opened)
    }

    @Test
    fun aNewVersionReplacesTheOneKept() {
        val fonts = DecodedFonts(folder)
        val old = assertNotNull(fonts.decoded("Libron-Regular", "1"))
        val new = assertNotNull(fonts.decoded("Libron-Regular", "2"))
        assertEquals(2, opened)
        assertTrue(new.exists())
        assertTrue(!old.exists())
        assertEquals(listOf(new.name), folder.list()!!.toList())
    }

    @Test
    fun keepsEachFontApart() {
        val fonts = DecodedFonts(folder)
        fonts.decoded("imported-1", "1")
        fonts.decoded("imported-12", "1")
        fonts.remove("imported-1")
        assertNotNull(fonts.decoded("imported-12", "1"))
        assertEquals(2, opened)
        fonts.decoded("imported-1", "1")
        assertEquals(3, opened)
    }

    @Test
    fun aFontRemovedWhileDecodingIsntKept() {
        val fonts = DecodedFonts(folder)
        val file = fonts.file("imported-1", "1") {
            fonts.remove("imported-1")
            ByteArrayInputStream(woff2)
        }
        assertNull(file)
        assertEquals(emptyList(), folder.list()!!.toList())
        // Imported again, it decodes as any font does.
        assertNotNull(fonts.decoded("imported-1", "1"))
    }

    @Test
    fun aFontRemovedWhileItFailsToDecodeIsTriedAgain() {
        val fonts = DecodedFonts(folder)
        assertNull(fonts.file("imported-3", "1") {
            fonts.remove("imported-3")
            ByteArrayInputStream(woff2.copyOf(100))
        })
        // Imported again under the same name, it's a new font.
        assertNotNull(fonts.decoded("imported-3", "1"))
    }

    @Test
    fun aFontTooLargeToDecodeIsntTriedAgain() {
        val fonts = DecodedFonts(folder)
        assertNull(fonts.file("imported-2", "1") { opened += 1; throw OutOfMemoryError() })
        assertNull(fonts.file("imported-2", "1") { opened += 1; ByteArrayInputStream(woff2) })
        assertEquals(1, opened)
        assertEquals(emptyList(), folder.list()!!.toList())
    }

    @Test
    fun decodesOneFontAtATime() {
        val fonts = DecodedFonts(folder)
        var decoding = 0
        var most = 0
        val threads = (1..4).map { n ->
            Thread {
                fonts.file("font-$n", "1") {
                    synchronized(this) { decoding += 1; most = maxOf(most, decoding) }
                    Thread.sleep(50)
                    synchronized(this) { decoding -= 1 }
                    ByteArrayInputStream(woff2)
                }
            }.apply { start() }
        }
        threads.forEach(Thread::join)
        assertEquals(1, most)
        assertEquals(4, folder.list()!!.size)
    }

    @Test
    fun aFontThatDoesNotDecodeIsNull() {
        val fonts = DecodedFonts(folder)
        assertNull(fonts.decoded("broken", "1", woff2.copyOf(100)))
        assertNull(fonts.file("unreadable", "1") { throw java.io.IOException("gone") })
        assertEquals(emptyList(), folder.list()!!.toList())
    }
}
