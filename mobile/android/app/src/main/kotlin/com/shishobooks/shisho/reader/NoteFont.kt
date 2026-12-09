package com.shishobooks.shisho.reader

import android.content.Context
import android.graphics.Typeface
import androidx.compose.ui.text.font.FontFamily
import com.shishobooks.shisho.core.DecodedFonts
import com.shishobooks.shisho.core.ImportedFont
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.NoteFamily
import com.shishobooks.shisho.core.ReaderFont
import com.shishobooks.shisho.core.StandardFont
import java.io.File
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The font a footnote's card is set in: the one the book sets around the
 * note reference, as the page draws it, as the web reader's popover takes
 * the book's font. A font the book carries itself isn't installed outside
 * the page, so the next family in the list stands in: Tinos for a serif and
 * Times, as the page draws them (StandardFont), and the system's own for the
 * other generic families. A font chosen in the reader's settings is read
 * from its own file instead. WOFF2 fonts, Tinos among them, are decoded
 * first, as Android can't read WOFF2: shipping Tinos as TrueType too would
 * add its four faces again at nearly three times the size.
 */
object NoteFont {
    /**
     * The family for css, a computed font-family list as getComputedStyle
     * gives it: Tinos for a serif once it's read ([readStandard]), the
     * system's serif before.
     */
    fun resolve(css: String): FontFamily = when (StandardFont.noteFamily(css)) {
        NoteFamily.Standard -> standard ?: FontFamily.Serif
        NoteFamily.SansSerif -> FontFamily.SansSerif
        NoteFamily.Monospace -> FontFamily.Monospace
        NoteFamily.Cursive -> FontFamily.Cursive
    }

    /** Tinos's regular face, once read; the card's text is plain. Only touched on the main thread. */
    private var standard: FontFamily? = null

    /** Reads Tinos for the cards, as the reader opens, so a note's card has it at once. */
    suspend fun readStandard(context: Context) {
        if (standard != null) return
        val face = StandardFont.faces.first { it.weight == "normal" && it.style == "normal" }
        standard = withContext(Dispatchers.IO) {
            try {
                decodedAsset(context, face.path)?.let(Typeface::createFromFile)?.let(::FontFamily)
            } catch (_: RuntimeException) {
                null
            }
        }
    }

    /** Typefaces read once: imported ids are never reused, so one stays right. Only touched on the main thread. */
    private val typefaces = mutableMapOf<ReaderFont, FontFamily?>()

    /**
     * The chosen font for the card, read from its own file, or null to keep
     * the book's: for the book's own font, and for a file Android can't
     * read. Read off the main thread: an imported font can run to tens of
     * megabytes, and a WOFF2 one is decoded the first time.
     */
    suspend fun chosen(font: ReaderFont, context: Context, store: ImportedFontStore): FontFamily? {
        if (font in typefaces) return typefaces[font]
        val family = withContext(Dispatchers.IO) { read(font, context, store) }
        typefaces[font] = family
        return family
    }

    /** The chosen font, if it's been read and Android can draw it. */
    fun cached(font: ReaderFont): FontFamily? = typefaces[font]

    /** Whether the chosen font has been read, or needs none, as the book's own. */
    fun isRead(font: ReaderFont): Boolean = font == ReaderFont.Book || font in typefaces

    private fun read(font: ReaderFont, context: Context, store: ImportedFontStore): FontFamily? {
        val typeface = try {
            when (font) {
                ReaderFont.Book -> null
                is ReaderFont.Bundled -> font.font.faces.firstOrNull { it.style == "normal" }?.let { face ->
                    if (face.format != "woff2") return@let Typeface.createFromAsset(context.assets, face.path)
                    decodedAsset(context, face.path)?.let(Typeface::createFromFile)
                }
                is ReaderFont.Imported -> store.fonts.value.firstOrNull { it.id == font.id }?.let { imported ->
                    val file = store.file(imported.id) ?: return@let null
                    if (imported.format != ImportedFont.Format.Woff2) return@let Typeface.createFromFile(file)
                    decoded(context).file(importedName(imported.id), file.lastModified().toString(), file::inputStream)?.let(Typeface::createFromFile)
                }
            }
        } catch (_: RuntimeException) {
            null
        }
        return typeface?.let(::FontFamily)
    }

    /** A WOFF2 font among the app's assets, decoded; again when the app is installed again, which is when its fonts can change. */
    private fun decodedAsset(context: Context, path: String): File? {
        val installed = File(context.applicationInfo.sourceDir).lastModified()
        return decoded(context).file(path.substringAfterLast('/').substringBeforeLast('.'), installed.toString()) { context.assets.open(path) }
    }

    /** WOFF2 fonts decoded for Android, kept in the app's cache. */
    @Volatile private var decodedFonts: DecodedFonts? = null

    /** One for the app, made once, so every decode shares its lock and what it knows of removed fonts. */
    private fun decoded(context: Context): DecodedFonts = decodedFonts ?: synchronized(this) {
        decodedFonts ?: DecodedFonts(context.cacheDir.resolve("decoded-fonts")).also { decodedFonts = it }
    }

    private fun importedName(id: Int) = "imported-$id"

    /** Drops a removed font's typeface, and its decoded copy. */
    fun forget(font: ReaderFont) {
        typefaces.remove(font)
        if (font is ReaderFont.Imported) decodedFonts?.remove(importedName(font.id))
    }

    /**
     * A note's text size in CSS pixels: 90% of the reader's font size, to
     * the half pixel, as the web reader's popover sets it (footnoteStyle in
     * app/libraries/readerSettings.ts).
     */
    fun size(readerSize: Double): Double = (readerSize * 0.9 * 2).roundToInt() / 2.0
}
