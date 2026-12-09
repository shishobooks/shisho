package com.shishobooks.shisho.core

import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The reader's fonts: the bundled ones, unmodified under their own names,
 * and fonts imported from the device's files, kept per installation and
 * removable.
 */
class ReaderFontsTest {
    private val base = "https://reader.shisho"
    private val folder: File = Files.createTempDirectory("fonts").toFile()

    /** Bytes a font file of each format starts with, and some after. */
    private fun font(format: ImportedFont.Format): ByteArray = when (format) {
        ImportedFont.Format.Truetype -> byteArrayOf(0, 1, 0, 0)
        ImportedFont.Format.Opentype -> "OTTO".toByteArray()
        ImportedFont.Format.Woff2 -> "wOF2".toByteArray()
    } + ByteArray(64) { it.toByte() }

    private fun ImportedFontStore.import(name: String, bytes: ByteArray, size: Long? = bytes.size.toLong()) =
        importFont(name, size) { ByteArrayInputStream(bytes) }

    /** The web reader's list, in its order. */
    @Test
    fun theBundledFontsAreTheWebReaders() {
        assertEquals(
            listOf("Libron", "Literata", "Atkinson Hyperlegible", "Noto Serif", "Noto Sans", "OpenDyslexic"),
            BundledFont.entries.map { it.displayName },
        )
        assertEquals(
            listOf("libron", "literata", "atkinson-hyperlegible", "noto-serif", "noto-sans", "opendyslexic"),
            BundledFont.entries.map { it.raw },
        )
        assertEquals(
            listOf(
                BundledFont.Face("fonts/literata/Literata-Variable.woff2", "woff2", "200 900", "normal"),
                BundledFont.Face("fonts/literata/Literata-Italic-Variable.woff2", "woff2", "200 900", "italic"),
            ),
            BundledFont.Literata.faces,
        )
        assertEquals(
            BundledFont.Face("fonts/opendyslexic/OpenDyslexic-Bold-Italic.woff2", "woff2", "bold", "italic"),
            BundledFont.OpenDyslexic.faces.last(),
        )
        assertEquals("sans-serif", BundledFont.NotoSans.fallback)
    }

    @Test
    fun anImportedFontIsKeptAndListedByItsFilesName() {
        val store = ImportedFontStore(folder)
        val font = store.import("My Serif.woff2", font(ImportedFont.Format.Woff2))
        assertEquals("My Serif", font.name)
        assertEquals(ImportedFont.Format.Woff2, font.format)
        assertEquals(listOf(font), store.fonts.value)
        // Another launch finds it.
        assertEquals(listOf(font), ImportedFontStore(folder).fonts.value)
        assertContentEquals(font(ImportedFont.Format.Woff2), assertNotNull(store.file(font.id)).readBytes())
    }

    /** Ids only grow, so a font removed and another imported never take each other's place in a setting. */
    @Test
    fun idsAreNeverReused() {
        val store = ImportedFontStore(folder)
        val first = store.import("One.ttf", font(ImportedFont.Format.Truetype))
        assertTrue(store.remove(first.id))
        val second = store.import("Two.otf", font(ImportedFont.Format.Opentype))
        assertTrue(second.id > first.id)
        assertEquals(ImportedFont.Format.Opentype, second.format)
        assertEquals(listOf("Two"), store.fonts.value.map { it.name })
        assertEquals(listOf("Two"), ImportedFontStore(folder).fonts.value.map { it.name })
    }

    @Test
    fun aRemovedFontIsGoneWithItsFile() {
        val store = ImportedFontStore(folder)
        val font = store.import("Gone.woff2", font(ImportedFont.Format.Woff2))
        assertTrue(store.remove(font.id))
        assertEquals(emptyList(), store.fonts.value)
        assertNull(store.file(font.id))
        assertEquals(emptyList(), ImportedFontStore(folder).fonts.value)
        assertFalse(store.remove(font.id))
    }

    /** Only TTF, OTF, and WOFF2, and only files that really are fonts, each refusal saying what was wrong. */
    @Test
    fun onlyFontsAreImported() {
        val store = ImportedFontStore(folder)
        assertEquals(FontImportError.WrongType("Notes.txt"), assertFailsWith<FontImportError> { store.import("Notes.txt", font(ImportedFont.Format.Woff2)) })
        assertEquals(FontImportError.NotAFont("Fake.ttf"), assertFailsWith<FontImportError> { store.import("Fake.ttf", "Copyright notice".toByteArray()) })
        assertEquals(emptyList(), store.fonts.value)
    }

    /** A font over 50 MB is refused before it's read, and when it turns out larger than it said. */
    @Test
    fun aHugeFontIsRefused() {
        val store = ImportedFontStore(folder)
        assertEquals(
            FontImportError.TooLarge("Big.ttf"),
            assertFailsWith<FontImportError> { store.importFont("Big.ttf", ImportedFontStore.LARGEST_FONT + 1L) { error("read") } },
        )
        val big = font(ImportedFont.Format.Truetype) + ByteArray(ImportedFontStore.LARGEST_FONT)
        assertEquals(FontImportError.TooLarge("Big.ttf"), assertFailsWith<FontImportError> { store.import("Big.ttf", big, size = null) })
        assertEquals(
            FontImportError.Unreadable("Lost.ttf"),
            assertFailsWith<FontImportError> { store.importFont("Lost.ttf", null) { throw IOException("gone") } },
        )
        assertEquals(emptyList(), store.fonts.value)
    }

    /** The app can judge a font more closely than its first bytes, as with Android's own font loader. */
    @Test
    fun theAppCanJudgeWhatsAFont() {
        val store = ImportedFontStore(folder, isFont = { false })
        assertFailsWith<FontImportError.NotAFont> { store.import("Real.ttf", font(ImportedFont.Format.Truetype)) }
    }

    /**
     * The page gets an imported font's faces at its own address, named by
     * id, so a file named like a bundled font can't take its place; a removed
     * one leaves the book's own fonts.
     */
    @Test
    fun anImportedFontsFaceIsNamedByItsId() {
        val store = ImportedFontStore(folder)
        val font = store.import("Libron.woff2", font(ImportedFont.Format.Woff2))
        val face = assertNotNull(ReaderFonts.face(ReaderFont.Imported(font.id), store.fonts.value, base))
        assertEquals("Imported Font ${font.id}", face.family)
        assertEquals(listOf(ReaderFontFace.Face("$base/imported-fonts/${font.id}", "woff2", "normal", "normal")), face.faces)
        assertNull(ReaderFonts.face(ReaderFont.Imported(font.id + 1), store.fonts.value, base))
        assertNull(ReaderFonts.face(ReaderFont.Book, store.fonts.value, base))
    }

    /** The font's name as the settings show it, or null for the book's own, which the app names; a font that's gone is the book's. */
    @Test
    fun aFontIsNamedByItsOwnName() {
        val imported = listOf(ImportedFont(2, "Mine", ImportedFont.Format.Woff2))
        assertEquals("Literata", ReaderFonts.name(ReaderFont.Bundled(BundledFont.Literata), imported))
        assertEquals("Mine", ReaderFonts.name(ReaderFont.Imported(2), imported))
        assertNull(ReaderFonts.name(ReaderFont.Imported(3), imported))
        assertNull(ReaderFonts.name(ReaderFont.Book, imported))
    }
}
