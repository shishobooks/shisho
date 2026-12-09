package com.shishobooks.shisho.core

import org.brotli.dec.BrotliInputStream
import java.io.ByteArrayOutputStream
import java.io.EOFException
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream

/** A WOFF2 file that doesn't decode: cut short, malformed, or larger than [Woff2.LARGEST]. */
class Woff2Exception(message: String, cause: Throwable? = null) : IOException(message, cause)

/**
 * WOFF2 (https://www.w3.org/TR/WOFF2/) decoded back to the TrueType or
 * OpenType file it was made from, so Android's font loader, which can't
 * read WOFF2, can draw it: Brotli, then the glyf, loca, and hmtx tables
 * rebuilt from their transformed forms, then the tables written out as an
 * sfnt with their checksums. Font collections aren't decoded.
 */
object Woff2 {
    /** The most the tables may decompress to, so a huge or hostile file can't take the app's memory. */
    const val LARGEST = 64 * 1024 * 1024

    /** Reads a WOFF2 file from input and writes the font it holds to output. */
    fun decode(input: InputStream, output: OutputStream) {
        val source = Source(input)
        if (source.u32() != SIGNATURE) throw Woff2Exception("not a WOFF2 file")
        val flavor = source.u32()
        if (flavor == COLLECTION) throw Woff2Exception("font collections aren't supported")
        source.u32() // length
        val count = source.u16()
        if (count == 0) throw Woff2Exception("no tables")
        source.u16() // reserved
        source.u32() // totalSfntSize
        val compressed = source.u32()
        // Versions, then the metadata and private blocks, which follow the font data.
        repeat(2) { source.u16() }
        repeat(5) { source.u32() }

        var offset = 0
        val tables = List(count) {
            val flags = source.u8()
            val known = flags and 0x3F
            val tag = if (known == 63) source.u32().toInt() else tagOf(KNOWN_TAGS[known])
            val version = flags shr 6
            val length = source.base128()
            // glyf and loca are transformed unless their version is 3; any other table only when it isn't 0.
            val transformed = if (tag == GLYF || tag == LOCA) version != 3 else version != 0
            val stored = if (transformed) source.base128() else length
            if (transformed && tag != GLYF && tag != LOCA && !(tag == HMTX && version == 1)) throw Woff2Exception("unknown transform $version of ${tagName(tag)}")
            if (tag == LOCA && transformed && stored != 0) throw Woff2Exception("a transformed loca holds data")
            Table(tag, length, transformed, offset, stored).also {
                offset += stored
                if (offset > LARGEST) throw Woff2Exception("tables larger than $LARGEST bytes")
            }
        }
        if (tables.map { it.tag }.toSet().size != tables.size) throw Woff2Exception("a table appears twice")
        val glyfTable = tables.firstOrNull { it.tag == GLYF }
        val locaTable = tables.firstOrNull { it.tag == LOCA }
        if ((glyfTable == null) != (locaTable == null) || glyfTable != null && glyfTable.transformed != locaTable!!.transformed) {
            throw Woff2Exception("glyf and loca don't match")
        }

        val data = decompress(source.input, compressed, offset)
        val built = mutableMapOf<Int, ByteArray>()
        var xMins: IntArray? = null
        if (glyfTable != null && glyfTable.transformed) {
            val glyphs = Glyf.rebuild(Reader(data, glyfTable.offset, glyfTable.stored))
            built[GLYF] = glyphs.glyf
            built[LOCA] = glyphs.loca
            xMins = glyphs.xMins
        }
        tables.firstOrNull { it.tag == HMTX && it.transformed }?.let { hmtx ->
            val mins = xMins ?: untransformedXMins(tables, data) ?: throw Woff2Exception("a transformed hmtx without glyf")
            val hhea = tables.firstOrNull { it.tag == HHEA && !it.transformed } ?: throw Woff2Exception("a transformed hmtx without hhea")
            if (hhea.length < 36) throw Woff2Exception("hhea is cut short")
            val metrics = Reader(data, hhea.offset + 34, 2).u16()
            built[HMTX] = rebuildHmtx(Reader(data, hmtx.offset, hmtx.stored), metrics, mins)
        }
        write(flavor.toInt(), tables, data, built, output)
    }

    private class Table(val tag: Int, val length: Int, val transformed: Boolean, val offset: Int, val stored: Int)

    /**
     * Each glyph's xMin from a glyf and loca kept as they were (the null
     * transform), which a transformed hmtx can leave its bearings to too:
     * loca's format from head, the glyph count from maxp, and an empty
     * glyph's xMin 0. Null without the tables.
     */
    private fun untransformedXMins(tables: List<Table>, data: ByteArray): IntArray? {
        fun table(tag: Int) = tables.firstOrNull { it.tag == tag && !it.transformed }
        val glyf = table(GLYF) ?: return null
        val loca = table(LOCA) ?: return null
        val head = table(HEAD) ?: return null
        val maxp = table(MAXP) ?: return null
        if (head.length < 54) throw Woff2Exception("head is cut short")
        if (maxp.length < 6) throw Woff2Exception("maxp is cut short")
        val longOffsets = Reader(data, head.offset + 50, 2).s16() != 0
        val glyphs = Reader(data, maxp.offset + 4, 2).u16()
        val offsets = Reader(data, loca.offset, loca.length)
        val starts = IntArray(glyphs + 1) { if (longOffsets) offsets.u32().toInt() else offsets.u16() * 2 }
        return IntArray(glyphs) { glyph ->
            val start = starts[glyph]
            val end = starts[glyph + 1]
            if (start < 0 || end < start || end > glyf.length) throw Woff2Exception("loca points past glyf")
            when {
                end == start -> 0
                end - start < 10 -> throw Woff2Exception("a glyph is cut short")
                else -> Reader(data, glyf.offset + start + 2, 2).s16()
            }
        }
    }

    /** The tables' data, Brotli-compressed into compressed bytes of input, decompressed to exactly size bytes. */
    private fun decompress(input: InputStream, compressed: Long, size: Int): ByteArray {
        val data = ByteArray(size)
        try {
            BrotliInputStream(Limited(input, compressed)).use { brotli ->
                var read = 0
                while (read < size) {
                    val n = brotli.read(data, read, size - read)
                    if (n < 0) throw Woff2Exception("the tables are cut short")
                    read += n
                }
                if (brotli.read() >= 0) throw Woff2Exception("the tables run past their lengths")
            }
        } catch (error: IOException) {
            throw error as? Woff2Exception ?: Woff2Exception("the tables don't decompress", error)
        } catch (error: RuntimeException) {
            // org.brotli's own errors, for data that isn't Brotli.
            throw Woff2Exception("the tables don't decompress", error)
        }
        return data
    }

    /** hmtx from its transformed form: advances, with left side bearings that match a glyph's xMin left out. */
    private fun rebuildHmtx(reader: Reader, metrics: Int, xMins: IntArray): ByteArray {
        val flags = reader.u8()
        val proportional = flags and 1 == 0
        val monospaced = flags and 2 == 0
        if (flags and 0xFC != 0 || proportional && monospaced) throw Woff2Exception("bad hmtx flags $flags")
        val glyphs = xMins.size
        if (metrics < 1 || metrics > glyphs) throw Woff2Exception("bad numberOfHMetrics $metrics")
        val advances = IntArray(metrics) { reader.u16() }
        val bearings = IntArray(glyphs) { glyph ->
            val stored = if (glyph < metrics) proportional else monospaced
            if (stored) reader.s16() else xMins[glyph]
        }
        val out = ByteArrayOutputStream(metrics * 4 + (glyphs - metrics) * 2)
        for (glyph in 0 until glyphs) {
            if (glyph < metrics) out.u16(advances[glyph])
            out.u16(bearings[glyph])
        }
        return out.toByteArray()
    }

    /** The sfnt: its header and table directory, sorted by tag, then each table on a 4-byte boundary, with its checksum and head's adjustment. */
    private fun write(flavor: Int, tables: List<Table>, data: ByteArray, built: Map<Int, ByteArray>, output: OutputStream) {
        class Out(val tag: Int, val bytes: ByteArray, val offset: Int, val length: Int)
        val sorted = tables.sortedBy { it.tag.toUInt() }.map { table ->
            built[table.tag]?.let { Out(table.tag, it, 0, it.size) } ?: run {
                if (table.stored != table.length) throw Woff2Exception("${tagName(table.tag)} isn't its stated length")
                Out(table.tag, data, table.offset, table.length)
            }
        }.map { table ->
            if (table.tag != HEAD) return@map table
            if (table.length < 12) throw Woff2Exception("head is cut short")
            // A copy, its checksum adjustment cleared until it's known.
            val head = table.bytes.copyOfRange(table.offset, table.offset + table.length)
            head.fill(0, 8, 12)
            Out(HEAD, head, 0, head.size)
        }
        val count = sorted.size
        val header = ByteArrayOutputStream(12 + 16 * count)
        val power = Integer.highestOneBit(count)
        header.u32(flavor)
        header.u16(count)
        header.u16(power * 16)
        header.u16(Integer.numberOfTrailingZeros(power))
        header.u16(count * 16 - power * 16)
        var offset = 12 + 16 * count
        var total = 0
        for (table in sorted) {
            val sum = checksum(table.bytes, table.offset, table.length)
            total += sum
            header.u32(table.tag)
            header.u32(sum)
            header.u32(offset)
            header.u32(table.length)
            offset += (table.length + 3) and 3.inv()
        }
        val head = header.toByteArray()
        total += checksum(head, 0, head.size)
        sorted.firstOrNull { it.tag == HEAD }?.let { putU32(it.bytes, 8, (0xB1B0AFBA - total.toUInt().toLong()).toInt()) }
        output.write(head)
        for (table in sorted) {
            output.write(table.bytes, table.offset, table.length)
            output.write(ByteArray(((table.length + 3) and 3.inv()) - table.length))
        }
    }

    /** A table's checksum: its big-endian 32-bit words summed, the last padded with zeros. */
    private fun checksum(bytes: ByteArray, offset: Int, length: Int): Int {
        var sum = 0
        var i = 0
        while (i < length) {
            var word = 0
            for (k in 0 until 4) word = (word shl 8) or (if (i + k < length) bytes[offset + i + k].toInt() and 0xFF else 0)
            sum += word
            i += 4
        }
        return sum
    }

    private fun putU32(bytes: ByteArray, at: Int, value: Int) {
        for (k in 0 until 4) bytes[at + k] = (value ushr (24 - 8 * k)).toByte()
    }

    private fun tagOf(name: String): Int = name.fold(0) { tag, char -> (tag shl 8) or char.code }

    private fun tagName(tag: Int): String = String(CharArray(4) { ((tag ushr (24 - 8 * it)) and 0xFF).toChar() })

    private val SIGNATURE = tagOf("wOF2").toLong()
    private val COLLECTION = tagOf("ttcf").toLong()
    private val GLYF = tagOf("glyf")
    private val LOCA = tagOf("loca")
    private val HMTX = tagOf("hmtx")
    private val HHEA = tagOf("hhea")
    private val HEAD = tagOf("head")
    private val MAXP = tagOf("maxp")

    /** The tags a table's flags can name by index, in the spec's order; 63 means the tag follows. */
    private val KNOWN_TAGS = listOf(
        "cmap", "head", "hhea", "hmtx", "maxp", "name", "OS/2", "post", "cvt ", "fpgm", "glyf", "loca", "prep", "CFF ", "VORG", "EBDT",
        "EBLC", "gasp", "hdmx", "kern", "LTSH", "PCLT", "VDMX", "vhea", "vmtx", "BASE", "GDEF", "GPOS", "GSUB", "EBSC", "JSTF", "MATH",
        "CBDT", "CBLC", "COLR", "CPAL", "SVG ", "sbix", "acnt", "avar", "bdat", "bloc", "bsln", "cvar", "fdsc", "feat", "fmtx", "fvar",
        "gvar", "hsty", "just", "lcar", "mort", "morx", "opbd", "prop", "trak", "Zapf", "Silf", "Glat", "Gloc", "Feat", "Sill",
    )

    /** The header and table directory, read from the start of the file. */
    private class Source(val input: InputStream) {
        fun u8(): Int = input.read().also { if (it < 0) throw Woff2Exception("cut short", EOFException()) }

        fun u16(): Int = (u8() shl 8) or u8()

        fun u32(): Long = (u16().toLong() shl 16) or u16().toLong()

        /** A UIntBase128: seven bits a byte, the high bit set on all but the last, in at most five bytes. */
        fun base128(): Int {
            var value = 0L
            repeat(5) { i ->
                val byte = u8()
                if (i == 0 && byte == 0x80) throw Woff2Exception("a number with a leading zero")
                value = (value shl 7) or (byte and 0x7F).toLong()
                if (value > LARGEST) throw Woff2Exception("a table larger than $LARGEST bytes")
                if (byte and 0x80 == 0) return value.toInt()
            }
            throw Woff2Exception("a number longer than five bytes")
        }
    }

    /** input, ending after length bytes. */
    private class Limited(private val input: InputStream, private var left: Long) : InputStream() {
        override fun read(): Int {
            if (left <= 0) return -1
            return input.read().also { if (it >= 0) left -= 1 }
        }

        override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
            if (left <= 0) return -1
            return input.read(buffer, offset, minOf(length.toLong(), left).toInt()).also { if (it > 0) left -= it }
        }
    }
}

/**
 * WOFF2 fonts decoded to sfnt files Android can load, kept in folder, a
 * cache, so each is decoded once rather than each time the app runs. Each
 * is kept by name, at a version that changes when its WOFF2 file might
 * have, and a new version replaces the one kept.
 */
class DecodedFonts(private val folder: File) {
    /**
     * The font name at version, decoded from the WOFF2 file open reads when
     * it isn't kept yet, or null when it doesn't decode. Safe to call at
     * once from several threads, even for one font: fonts decode one at a
     * time, as the font list asks for every font at once and each decode
     * holds its font's tables in memory. One that doesn't decode, or runs
     * out of memory, isn't tried again while the app runs.
     */
    fun file(name: String, version: String, open: () -> InputStream): File? {
        val file = File(folder, "$name$SEPARATOR$version.ttf")
        if (file.isFile) return file
        synchronized(decoding) {
            if (file.isFile) return file
            if (synchronized(this) { file.name in failed }) return null
            val removals = synchronized(this) { removed[name] ?: 0 }
            val partial = try {
                folder.mkdirs()
                File.createTempFile("decoding", ".partial", folder)
            } catch (_: IOException) {
                return null
            }
            try {
                open().buffered().use { input -> partial.outputStream().buffered().use { Woff2.decode(input, it) } }
                // A font removed while it decoded stays removed.
                synchronized(this) {
                    if ((removed[name] ?: 0) != removals || !partial.renameTo(file)) return null
                }
            } catch (_: Woff2Exception) {
                failedToDecode(name, file, removals)
                return null
            } catch (_: OutOfMemoryError) {
                failedToDecode(name, file, removals)
                return null
            } catch (_: IOException) {
                return null
            } catch (_: SecurityException) {
                return null
            } finally {
                partial.delete()
            }
        }
        kept(name).filter { it != file }.forEach(File::delete)
        return file
    }

    /** Remembers that file didn't decode, unless its font was removed meanwhile, as one imported again is a new font. */
    @Synchronized
    private fun failedToDecode(name: String, file: File, removals: Int) {
        if ((removed[name] ?: 0) == removals) failed += file.name
    }

    /** Drops the font name, at any version. */
    @Synchronized
    fun remove(name: String) {
        removed[name] = (removed[name] ?: 0) + 1
        failed.removeAll { it.startsWith("$name$SEPARATOR") }
        kept(name).forEach(File::delete)
    }

    /** How many times each font has been removed, so a decode already under way when it was doesn't keep it. */
    private val removed = mutableMapOf<String, Int>()

    /** The files, by name, of fonts that didn't decode. */
    private val failed = mutableSetOf<String>()

    /** Held while a font decodes. */
    private val decoding = Any()

    private fun kept(name: String): List<File> = folder.listFiles { _, file -> file.startsWith("$name$SEPARATOR") }.orEmpty().toList()

    private companion object {
        /** Between a font's name and its version in a file's name: neither has it. */
        const val SEPARATOR = "@"
    }
}

/** Big-endian values from bytes, between offset and offset + length, failing past the end. */
internal class Reader(private val bytes: ByteArray, offset: Int, length: Int) {
    private val end = offset + length
    var position = offset
        private set

    init {
        if (offset < 0 || length < 0 || end > bytes.size) throw Woff2Exception("a stream runs past its table")
    }

    fun u8(): Int {
        if (position >= end) throw Woff2Exception("a stream is cut short")
        return bytes[position++].toInt() and 0xFF
    }

    fun u16(): Int = (u8() shl 8) or u8()

    fun s16(): Int = u16().toShort().toInt()

    fun u32(): Long = (u16().toLong() shl 16) or u16().toLong()

    /** A 255UInt16: one byte, or a marker and one or two more. */
    fun u255(): Int = when (val code = u8()) {
        253 -> u16()
        254 -> 253 * 2 + u8()
        255 -> 253 + u8()
        else -> code
    }

    fun skip(count: Int) {
        if (count > end - position) throw Woff2Exception("a stream is cut short")
        position += count
    }

    /** The next count bytes, as a reader of their own. */
    fun take(count: Int): Reader {
        if (count < 0 || count > end - position) throw Woff2Exception("a stream is cut short")
        return Reader(bytes, position, count).also { position += count }
    }

    /** Copies the next count bytes to out. */
    fun copy(count: Int, out: ByteArrayOutputStream) {
        if (count > end - position) throw Woff2Exception("a stream is cut short")
        out.write(bytes, position, count)
        position += count
    }

    /** Copies the bytes from start, a position already passed, to the current one, to out. */
    fun copySince(start: Int, out: ByteArrayOutputStream) {
        out.write(bytes, start, position - start)
    }

    /** Whether bit index is set, counting from the high bit of the first byte. */
    fun bit(index: Int): Boolean {
        val at = position + (index shr 3)
        if (at >= end) throw Woff2Exception("a bitmap is cut short")
        return (bytes[at].toInt() shr (7 - (index and 7))) and 1 == 1
    }
}

/** The glyf and loca tables rebuilt from WOFF2's transformed glyf, with each glyph's xMin for hmtx. */
internal class Glyf private constructor(val glyf: ByteArray, val loca: ByteArray, val xMins: IntArray) {
    companion object {
        fun rebuild(table: Reader): Glyf {
            table.u16() // reserved
            val options = table.u16()
            val count = table.u16()
            val indexFormat = table.u16()
            if (indexFormat > 1) throw Woff2Exception("bad indexFormat $indexFormat")
            val sizes = IntArray(7) {
                val size = table.u32()
                if (size > Woff2.LARGEST) throw Woff2Exception("a glyf stream larger than ${Woff2.LARGEST} bytes")
                size.toInt()
            }
            val contours = table.take(sizes[0])
            val points = table.take(sizes[1])
            val flags = table.take(sizes[2])
            val glyphs = table.take(sizes[3])
            val composites = table.take(sizes[4])
            val boxes = table.take(sizes[5])
            val instructions = table.take(sizes[6])
            val overlaps = if (options and 1 != 0) table.take((count + 7) shr 3) else null
            val boxBitmap = boxes.take(((count + 31) shr 5) shl 2)

            val glyf = ByteArrayOutputStream()
            val offsets = IntArray(count + 1)
            val xMins = IntArray(count)
            for (glyph in 0 until count) {
                offsets[glyph] = glyf.size()
                val contourCount = contours.s16()
                val hasBox = boxBitmap.bit(glyph)
                when {
                    contourCount == 0 -> if (hasBox) throw Woff2Exception("an empty glyph with a bounding box")
                    contourCount == -1 -> {
                        if (!hasBox) throw Woff2Exception("a composite glyph without a bounding box")
                        glyf.u16(-1)
                        xMins[glyph] = copyBox(boxes, glyf)
                        // The components as they are, then their instructions.
                        val start = composites.position
                        val instructed = skipComponents(composites)
                        composites.copySince(start, glyf)
                        if (instructed) {
                            val size = glyphs.u255()
                            glyf.u16(size)
                            instructions.copy(size, glyf)
                        }
                    }
                    contourCount > 0 -> xMins[glyph] = simple(
                        contourCount, points, flags, glyphs, instructions, if (hasBox) boxes else null, overlaps?.bit(glyph) == true, glyf,
                    )
                    else -> throw Woff2Exception("a glyph with $contourCount contours")
                }
                // Each glyph on a 4-byte boundary, which either loca format can point to.
                while (glyf.size() and 3 != 0) glyf.write(0)
            }
            offsets[count] = glyf.size()
            val loca = ByteArrayOutputStream((count + 1) * (if (indexFormat == 0) 2 else 4))
            for (offset in offsets) {
                if (indexFormat == 0) {
                    if (offset > 0x1FFFE) throw Woff2Exception("glyf is too large for a short loca")
                    loca.u16(offset shr 1)
                } else {
                    loca.u32(offset)
                }
            }
            return Glyf(glyf.toByteArray(), loca.toByteArray(), xMins)
        }

        /** Copies a glyph's bounding box from the box stream, returning its xMin. */
        private fun copyBox(boxes: Reader, out: ByteArrayOutputStream): Int {
            val xMin = boxes.s16()
            out.u16(xMin)
            repeat(3) { out.u16(boxes.s16()) }
            return xMin
        }

        /** Moves past a composite glyph's components, returning whether it has instructions. */
        private fun skipComponents(composites: Reader): Boolean {
            var instructed = false
            do {
                val flags = composites.u16()
                composites.skip(2) // glyphIndex
                // ARG_1_AND_2_ARE_WORDS; then WE_HAVE_A_SCALE, WE_HAVE_AN_X_AND_Y_SCALE, or WE_HAVE_A_TWO_BY_TWO.
                var size = if (flags and 0x0001 != 0) 4 else 2
                size += when {
                    flags and 0x0008 != 0 -> 2
                    flags and 0x0040 != 0 -> 4
                    flags and 0x0080 != 0 -> 8
                    else -> 0
                }
                composites.skip(size)
                if (flags and 0x0100 != 0) instructed = true
            } while (flags and 0x0020 != 0)
            return instructed
        }

        /** Writes a simple glyph, returning its xMin. */
        private fun simple(
            contourCount: Int, points: Reader, flagStream: Reader, glyphs: Reader, instructions: Reader, box: Reader?, overlap: Boolean,
            out: ByteArrayOutputStream,
        ): Int {
            val ends = IntArray(contourCount)
            var total = 0
            for (contour in 0 until contourCount) {
                total += points.u255()
                if (total > 0xFFFF) throw Woff2Exception("a glyph with too many points")
                ends[contour] = total - 1
            }
            val xs = IntArray(total)
            val ys = IntArray(total)
            val onCurve = BooleanArray(total)
            var x = 0
            var y = 0
            for (point in 0 until total) {
                val flag = flagStream.u8()
                onCurve[point] = flag and 0x80 == 0
                val triplet = flag and 0x7F
                val dx: Int
                val dy: Int
                when {
                    triplet < 10 -> {
                        dx = 0
                        dy = signed(triplet, ((triplet and 14) shl 7) + glyphs.u8())
                    }
                    triplet < 20 -> {
                        dx = signed(triplet, (((triplet - 10) and 14) shl 7) + glyphs.u8())
                        dy = 0
                    }
                    triplet < 84 -> {
                        val b0 = triplet - 20
                        val b1 = glyphs.u8()
                        dx = signed(triplet, 1 + (b0 and 0x30) + (b1 shr 4))
                        dy = signed(triplet shr 1, 1 + ((b0 and 0x0C) shl 2) + (b1 and 0x0F))
                    }
                    triplet < 120 -> {
                        val b0 = triplet - 84
                        dx = signed(triplet, 1 + ((b0 / 12) shl 8) + glyphs.u8())
                        dy = signed(triplet shr 1, 1 + (((b0 % 12) shr 2) shl 8) + glyphs.u8())
                    }
                    triplet < 124 -> {
                        val b1 = glyphs.u8()
                        val b2 = glyphs.u8()
                        val b3 = glyphs.u8()
                        dx = signed(triplet, (b1 shl 4) + (b2 shr 4))
                        dy = signed(triplet shr 1, ((b2 and 0x0F) shl 8) + b3)
                    }
                    else -> {
                        dx = signed(triplet, glyphs.u16())
                        dy = signed(triplet shr 1, glyphs.u16())
                    }
                }
                x += dx
                y += dy
                xs[point] = x
                ys[point] = y
            }
            val instructionCount = glyphs.u255()

            out.u16(contourCount)
            val xMin = if (box != null) {
                copyBox(box, out)
            } else {
                val xMin = xs.minOrNull() ?: 0
                out.u16(xMin)
                out.u16(ys.minOrNull() ?: 0)
                out.u16(xs.maxOrNull() ?: 0)
                out.u16(ys.maxOrNull() ?: 0)
                xMin
            }
            for (end in ends) out.u16(end)
            out.u16(instructionCount)
            instructions.copy(instructionCount, out)
            writeOutline(xs, ys, onCurve, overlap, out)
            return xMin
        }

        /** The point's sign from the triplet flag's low bit: set is positive. */
        private fun signed(flag: Int, value: Int): Int = if (flag and 1 != 0) value else -value

        /** A simple glyph's flags, run-length coded, then its x and y deltas, each in a byte where it fits. */
        private fun writeOutline(xs: IntArray, ys: IntArray, onCurve: BooleanArray, overlap: Boolean, out: ByteArrayOutputStream) {
            val count = xs.size
            val flags = IntArray(count)
            val xBytes = ByteArrayOutputStream(count * 2)
            val yBytes = ByteArrayOutputStream(count * 2)
            var lastX = 0
            var lastY = 0
            for (point in 0 until count) {
                var flag = if (onCurve[point]) ON_CURVE else 0
                if (point == 0 && overlap) flag = flag or OVERLAP_SIMPLE
                flag = flag or delta(xs[point] - lastX, X_SHORT, X_SAME_OR_POSITIVE, xBytes)
                flag = flag or delta(ys[point] - lastY, Y_SHORT, Y_SAME_OR_POSITIVE, yBytes)
                lastX = xs[point]
                lastY = ys[point]
                flags[point] = flag
            }
            var point = 0
            while (point < count) {
                val flag = flags[point]
                var repeats = 0
                while (point + 1 + repeats < count && flags[point + 1 + repeats] == flag && repeats < 255) repeats++
                if (repeats > 0) {
                    out.write(flag or REPEAT)
                    out.write(repeats)
                } else {
                    out.write(flag)
                }
                point += 1 + repeats
            }
            xBytes.writeTo(out)
            yBytes.writeTo(out)
        }

        /** Writes one coordinate's delta, returning its flag bits. */
        private fun delta(delta: Int, short: Int, sameOrPositive: Int, out: ByteArrayOutputStream): Int = when {
            delta == 0 -> sameOrPositive
            delta in -255..255 -> {
                out.write(kotlin.math.abs(delta))
                short or (if (delta > 0) sameOrPositive else 0)
            }
            else -> {
                out.u16(delta)
                0
            }
        }

        private const val ON_CURVE = 0x01
        private const val X_SHORT = 0x02
        private const val Y_SHORT = 0x04
        private const val REPEAT = 0x08
        private const val X_SAME_OR_POSITIVE = 0x10
        private const val Y_SAME_OR_POSITIVE = 0x20
        private const val OVERLAP_SIMPLE = 0x40
    }
}

private fun ByteArrayOutputStream.u16(value: Int) {
    write(value ushr 8 and 0xFF)
    write(value and 0xFF)
}

private fun ByteArrayOutputStream.u32(value: Int) {
    u16(value ushr 16)
    u16(value and 0xFFFF)
}

private fun ByteArrayOutputStream.u32(value: Long) = u32(value.toInt())
