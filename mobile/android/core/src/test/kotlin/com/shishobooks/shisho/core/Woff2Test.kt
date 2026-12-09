package com.shishobooks.shisho.core

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.ByteBuffer
import java.security.MessageDigest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

/**
 * WOFF2 fonts decode to the font fontTools decodes them to, as a valid
 * sfnt: the reader's bundled fonts, and small subsets of Noto Sans (test
 * resources, under its license) whose hmtx is transformed each way and
 * whose glyf marks overlapping contours.
 *
 * Each reference is fontTools 4.69's decoding of the file: its glyph count;
 * its tables; a SHA-256 of every table but glyf and loca, each as its tag,
 * its length in four bytes, and its bytes, in tag order, with head's
 * checkSumAdjustment zeroed; and a SHA-256 of its outlines, one line a
 * glyph, as [outlineLines] writes them. A bundled font that changes needs
 * its reference made again the same way.
 */
class Woff2Test {
    private data class Reference(val file: String, val glyphs: Int, val tags: String, val tables: String, val outlines: String?)

    private val references = listOf(
        Reference(
            "AtkinsonHyperlegible-Bold.woff2", 369, "GDEF GPOS GSUB OS/2 cmap cvt_ fpgm gasp glyf head hhea hmtx loca maxp name post prep",
            "878d9e8f8a75961aed58b7e4d933a80cf36602e7e7dfb8dd831a0b04837cec67", "d6a59a8ab5d6cfbbf2061edcb8918dfd77b75dcf453354a627659ab0562d8832",
        ),
        Reference(
            "AtkinsonHyperlegible-BoldItalic.woff2", 368, "GDEF GPOS GSUB OS/2 cmap cvt_ fpgm gasp glyf head hhea hmtx loca maxp name post prep",
            "f04653d276fc7d7a96734388849863a9eb2bd8a171ce0445ceb1402ea916dc62", "a0499596b08b00593b60f27b2246f801b101d7f0d2e5c4d22772f4dd7e7c1750",
        ),
        Reference(
            "AtkinsonHyperlegible-Italic.woff2", 368, "GDEF GPOS GSUB OS/2 cmap cvt_ fpgm gasp glyf head hhea hmtx loca maxp name post prep",
            "d63a977637f8cb680d598853aa5b6da0a01cc76f52cc058c096269de180ef3b7", "5b222df961e8d7b497fb381616be3d15726aae061105649a8745f2c1baa5b116",
        ),
        Reference(
            "AtkinsonHyperlegible-Regular.woff2", 369, "GDEF GPOS GSUB OS/2 cmap cvt_ fpgm gasp glyf head hhea hmtx loca maxp name post prep",
            "31448efa14288d30172c028e48b9b4ee78de222be96e32c2afe021e1b126f1e3", "044e69884f7dae75fc356e8542137cbf7b55c84ab8dfc2eae4b01179f658e05f",
        ),
        Reference(
            "Libron-Bold.woff2", 1229, "GDEF GPOS GSUB OS/2 cmap glyf head hhea hmtx loca maxp name post",
            "e7dcd29903cbfd4fd8e5936b56b538f1f660bfcf61c675c7e88221aa754ecb3d", "ce00b034aa28e07b4910aa6957de0f30bc9eac97e85fd5d4b2d4b0fe44f55d63",
        ),
        Reference(
            "Libron-BoldItalic.woff2", 1229, "GDEF GPOS GSUB OS/2 cmap glyf head hhea hmtx loca maxp name post",
            "147aa1f0ae9cdeace4ab01dadb1521a2622a89064a2e95cdeadc05a1bb9bd213", "82ba2ee64e53ee10f7e83b3c799b92deabc79eafd139729bc3ae9de9ffb81137",
        ),
        Reference(
            "Libron-Italic.woff2", 1229, "GDEF GPOS GSUB OS/2 cmap glyf head hhea hmtx loca maxp name post",
            "c8d12eec2d11ceddda3f0a3ea8f7939f12579a1b59d894bbf5ca448173036f45", "2cc396dc2f7d10cc7af208e7e11e16dad330b9cd62d22f228d68d7f7e82dfc74",
        ),
        Reference(
            "Libron-Regular.woff2", 1230, "GDEF GPOS GSUB OS/2 cmap glyf head hhea hmtx loca maxp name post",
            "25f0572003675dd8f590e386a101c8947acff0533914d72811cbde53ba15a3ab", "f4e799e1afe8209ec6a2221060e93e5e942e6aa96e84eb08caea3a17396ce5cb",
        ),
        Reference(
            "Literata-Italic-Variable.woff2", 1769,
            "GDEF GPOS GSUB HVAR MVAR OS/2 STAT VVAR avar cmap fvar gasp glyf gvar head hhea hmtx loca maxp name post prep vhea vmtx",
            "217e42eb474329436d47aa9728d0cd664285d6e5081c58f50dedb32dc561857d", "6b13e53aa13e330fc9a04262b620d57a76c4e9243f34ed1749916dd2a02754e0",
        ),
        Reference(
            "Literata-Variable.woff2", 1789,
            "GDEF GPOS GSUB HVAR MVAR OS/2 STAT VVAR avar cmap fvar gasp glyf gvar head hhea hmtx loca maxp name post prep vhea vmtx",
            "561bb6c280a547a2db8512f2800bb6caef8612d01179d3a2615a3198ad23beb1", "401af319a46afe0e77300e9ff1d8b40cb01256fdb73764a84e49795626de5122",
        ),
        Reference(
            "OpenDyslexic-Bold-Italic.woff2", 1893, "CFF_ COLR CPAL GDEF GPOS GSUB OS/2 cmap head hhea hmtx maxp name post",
            "1bf99487490c53b8cdc9531d3f14859650c91a19e2fe6118f141762740dc60e9", null,
        ),
        Reference(
            "OpenDyslexic-Bold.woff2", 1786, "CFF_ GDEF GPOS GSUB OS/2 cmap head hhea hmtx maxp name post",
            "5d4b25ae42ab3f852c80e88627aac02d651770de2864aec0fb201c5bcf881005", null,
        ),
        Reference(
            "OpenDyslexic-Italic.woff2", 1786, "CFF_ GDEF GPOS GSUB OS/2 cmap head hhea hmtx maxp name post",
            "12f0c1728d5bd0ea660405d7b82722ac2923317adf2f680bb71e8decfaa10d29", null,
        ),
        Reference(
            "OpenDyslexic-Regular.woff2", 1786, "CFF_ GDEF GPOS GSUB OS/2 cmap head hhea hmtx maxp name post",
            "f0cd26afd174bfd896dddc5237403e60f5b66b95a84f697ed0dce8822cf27939", null,
        ),
    )

    /** The reader's fonts, which the app copies from the web app's. */
    private val bundled = File("../../../app/assets/fonts")

    private fun decode(bytes: ByteArray): ByteArray = ByteArrayOutputStream().also { Woff2.decode(ByteArrayInputStream(bytes), it) }.toByteArray()

    private fun resource(name: String): ByteArray = javaClass.getResourceAsStream("/woff2/$name")!!.use { it.readBytes() }

    @Test
    fun decodesEachBundledWoff2ToTheFontFontToolsDecodes() {
        val files = bundled.walk().filter { it.extension == "woff2" }.sortedBy { it.name }.toList()
        assertEquals(references.map { it.file }.sorted(), files.map { it.name }, "a bundled WOFF2 font without a reference, or a reference to one that's gone")
        for (file in files) checkDecodes(decode(file.readBytes()), references.single { it.file == file.name })
    }

    @Test
    fun rebuildsATransformedHmtxWhicheverBearingsItLeavesOut() {
        // Each subset's glyf marks overlapping contours, and its last three
        // glyphs share an advance; "NoBearings" leaves every bearing to the
        // glyphs' xMin, the others keep the leading or trailing ones.
        val outlines = "1a93c1368a3a0db6be4794f194c876b92574c6f4e76dd9b07c3ba39e97044f5a"
        val tags = "GDEF GPOS GSUB OS/2 STAT cmap gasp glyf head hhea hmtx loca maxp name post prep"
        for ((name, tables) in listOf(
            "HmtxNoBearings" to "288f05eb87029ba925479351b5f2fa53772bed9db739a3ba08f778e5deb60bc1",
            "HmtxLeadingBearings" to "3148bb337c954349338670cade09703f91c1c429afa75ca16e378742979cf67b",
            "HmtxTrailingBearings" to "44630f33f8ce9c9b52c1a96a3f570d14f53c9e7b6091555f5ccfab4cc52b6759",
        )) {
            val file = "NotoSans-Subset-$name.woff2"
            checkDecodes(decode(resource(file)), Reference(file, 24, tags, tables, outlines))
        }
    }

    @Test
    fun rebuildsATransformedHmtxFromAGlyfLeftAsItWas() {
        // "HmtxNoBearings" again, its glyf and loca kept whole (the null
        // transform) and only hmtx transformed, as fontTools makes it with
        // transform_tables={"hmtx"}: the bearings come from the glyphs' own xMin.
        val file = "NotoSans-Subset-HmtxOnly.woff2"
        checkDecodes(
            decode(resource(file)),
            Reference(
                file, 24, "GDEF GPOS GSUB OS/2 STAT cmap gasp glyf head hhea hmtx loca maxp name post prep",
                "288f05eb87029ba925479351b5f2fa53772bed9db739a3ba08f778e5deb60bc1", "1a93c1368a3a0db6be4794f194c876b92574c6f4e76dd9b07c3ba39e97044f5a",
            ),
        )
    }

    @Test
    fun refusesAFileThatIsNotWoff2() {
        val font = bundled.resolve("noto-sans/NotoSans-Variable.ttf").readBytes()
        assertFailsWith<Woff2Exception> { decode(font) }
        assertFailsWith<Woff2Exception> { decode(ByteArray(0)) }
    }

    @Test
    fun refusesAFileCutShortAnywhere() {
        val bytes = bundled.resolve("libron/Libron-Regular.woff2").readBytes()
        // The last few bytes can be padding, past the font data.
        for (length in listOf(10, 48, 60, 200, bytes.size / 2, bytes.size - 16)) {
            assertFailsWith<Woff2Exception>("cut to $length bytes") { decode(bytes.copyOf(length)) }
        }
    }

    @Test
    fun refusesDamagedFontDataWithItsOwnError() {
        val bytes = bundled.resolve("atkinson-hyperlegible/AtkinsonHyperlegible-Regular.woff2").readBytes()
        // Anything else thrown would escape the callers, who catch IOException.
        for (at in listOf(120, 400, 2000, bytes.size - 100)) {
            val damaged = bytes.copyOf().also { it[at] = (it[at].toInt() xor 0x5A).toByte() }
            try {
                decode(damaged)
            } catch (_: Woff2Exception) {
                // Refused, as it should be when the damage shows.
            }
        }
    }

    @Test
    fun refusesAFontCollection() {
        val bytes = resource("NotoSans-Subset-HmtxNoBearings.woff2").copyOf()
        "ttcf".forEachIndexed { i, char -> bytes[4 + i] = char.code.toByte() }
        assertFailsWith<Woff2Exception> { decode(bytes) }
    }

    /** sfnt is a valid font with the reference's glyphs, tables, and outlines. */
    private fun checkDecodes(sfnt: ByteArray, reference: Reference) {
        val font = Sfnt(sfnt, reference.file)
        assertEquals(reference.tags, font.tags.joinToString(" ") { it.replace(' ', '_') }, reference.file)
        assertEquals(reference.glyphs, font.u16("maxp", 4), reference.file)
        assertEquals(reference.tables, font.tablesDigest(), "${reference.file}'s tables")
        reference.outlines?.let { assertEquals(it, sha256(font.outlineLines().joinToString("\n").toByteArray()), "${reference.file}'s outlines") }
    }

    /** An sfnt, its directory checked as it's read: sorted, in bounds, and every checksum right. */
    private class Sfnt(val bytes: ByteArray, val name: String) {
        private val buffer = ByteBuffer.wrap(bytes)
        private val tables = mutableMapOf<String, Pair<Int, Int>>()
        val tags: List<String>

        init {
            val count = u16(4)
            val power = Integer.highestOneBit(count)
            assertEquals(listOf(power * 16, Integer.numberOfTrailingZeros(power), count * 16 - power * 16), listOf(u16(6), u16(8), u16(10)), name)
            tags = (0 until count).map { i ->
                val record = 12 + i * 16
                val tag = String(bytes, record, 4, Charsets.ISO_8859_1)
                val offset = buffer.getInt(record + 8)
                val length = buffer.getInt(record + 12)
                assertTrue(offset % 4 == 0 && offset >= 12 + count * 16 && offset + length <= bytes.size, "$name: $tag is out of place")
                val stored = buffer.getInt(record + 4)
                val sum = if (tag == "head") checksum(bytes.copyOfRange(offset, offset + length).also { it.fill(0, 8, 12) }) else checksum(bytes.copyOfRange(offset, offset + length))
                assertEquals(stored, sum, "$name: $tag's checksum")
                tables[tag] = offset to length
                tag
            }
            assertEquals(tags.sortedBy { it.toByteArray(Charsets.ISO_8859_1).joinToString { b -> "%02x".format(b) } }, tags, "$name's tables aren't sorted")
            assertEquals(0xB1B0AFBA.toInt(), checksum(bytes), "$name's checksum adjustment")
        }

        fun table(tag: String): ByteArray = tables.getValue(tag).let { (offset, length) -> bytes.copyOfRange(offset, offset + length) }

        fun u16(at: Int): Int = buffer.getShort(at).toInt() and 0xFFFF

        fun u16(tag: String, at: Int): Int = u16(tables.getValue(tag).first + at)

        fun tablesDigest(): String {
            val digest = MessageDigest.getInstance("SHA-256")
            for (tag in tags) {
                if (tag == "glyf" || tag == "loca") continue
                val data = table(tag)
                if (tag == "head") data.fill(0, 8, 12)
                digest.update(tag.toByteArray(Charsets.ISO_8859_1))
                digest.update(ByteBuffer.allocate(4).putInt(data.size).array())
                digest.update(data)
            }
            return digest.digest().joinToString("") { "%02x".format(it) }
        }

        /**
         * One line a glyph: "E" for an empty one; for a simple one, "S", its
         * contours, bounding box, contour ends, each point on the curve or
         * not, whether it overlaps, its points, and its instructions in hex;
         * for a composite, "C", its box, each component's glyph, flags that
         * aren't about its encoding, arguments ("p" before point numbers),
         * and 2.14 transform, then its instructions.
         */
        fun outlineLines(): List<String> {
            val long = buffer.getShort(tables.getValue("head").first + 50).toInt() == 1
            val loca = ByteBuffer.wrap(table("loca"))
            val glyf = table("glyf")
            val count = u16("maxp", 4)
            val offsets = IntArray(count + 1) { if (long) loca.getInt(it * 4) else (loca.getShort(it * 2).toInt() and 0xFFFF) * 2 }
            assertEquals(glyf.size, offsets[count], "$name: loca's end")
            return (0 until count).map { glyph ->
                assertTrue(offsets[glyph] <= offsets[glyph + 1], "$name: loca goes back at $glyph")
                if (offsets[glyph] == offsets[glyph + 1]) "E" else GlyphLine(ByteBuffer.wrap(glyf, offsets[glyph], offsets[glyph + 1] - offsets[glyph]).slice()).line()
            }
        }
    }

    private class GlyphLine(private val data: ByteBuffer) {
        private fun s16() = data.getShort().toInt()
        private fun u16() = data.getShort().toInt() and 0xFFFF
        private fun u8() = data.get().toInt() and 0xFF
        private fun s8() = data.get().toInt()

        fun line(): String {
            val contours = s16()
            val box = List(4) { s16() }.joinToString(" ")
            return if (contours >= 0) simple(contours, box) else composite(box)
        }

        private fun instructions(): String = ByteArray(u16()).also { data.get(it) }.joinToString("") { "%02x".format(it) }

        private fun simple(contours: Int, box: String): String {
            val ends = List(contours) { u16() }
            val instructions = instructions()
            val count = ends.last() + 1
            val flags = IntArray(count)
            var i = 0
            while (i < count) {
                val flag = u8()
                flags[i++] = flag
                if (flag and 8 != 0) repeat(u8()) { flags[i++] = flag }
            }
            fun coordinates(short: Int, same: Int): List<Int> {
                var value = 0
                return flags.map { flag ->
                    value += when {
                        flag and short != 0 -> u8().let { if (flag and same != 0) it else -it }
                        flag and same != 0 -> 0
                        else -> s16()
                    }
                    value
                }
            }
            val xs = coordinates(2, 0x10)
            val ys = coordinates(4, 0x20)
            val onCurve = flags.joinToString("") { if (it and 1 != 0) "1" else "0" }
            val overlap = if (flags[0] and 0x40 != 0) 1 else 0
            val points = xs.indices.joinToString(";") { "${xs[it]},${ys[it]}" }
            return "S $contours $box ${ends.joinToString(",")} $onCurve $overlap $points $instructions"
        }

        private fun composite(box: String): String {
            val components = mutableListOf<String>()
            var instructed = false
            do {
                val flags = u16()
                val glyph = u16()
                val words = flags and 1 != 0
                val xy = flags and 2 != 0
                val args = when {
                    words && xy -> "${s16()},${s16()}"
                    words -> "p${u16()},${u16()}"
                    xy -> "${s8()},${s8()}"
                    else -> "p${u8()},${u8()}"
                }
                val transform = when {
                    flags and 0x08 != 0 -> s16().let { listOf(it, 0, 0, it) }
                    flags and 0x40 != 0 -> listOf(s16(), s16()).let { (x, y) -> listOf(x, 0, 0, y) }
                    flags and 0x80 != 0 -> List(4) { s16() }
                    else -> listOf(16384, 0, 0, 16384)
                }
                if (flags and 0x100 != 0) instructed = true
                components += "$glyph,${flags and 0x1E14},$args,${transform.joinToString(",")}"
            } while (flags and 0x20 != 0)
            return "C $box ${components.joinToString(";")} ${if (instructed) instructions() else ""}"
        }
    }

    private companion object {
        fun checksum(bytes: ByteArray): Int {
            var sum = 0
            for (i in bytes.indices step 4) {
                var word = 0
                for (k in 0 until 4) word = (word shl 8) or (if (i + k < bytes.size) bytes[i + k].toInt() and 0xFF else 0)
                sum += word
            }
            return sum
        }

        fun sha256(bytes: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
    }
}
