package com.shishobooks.shisho.reader

import android.content.Context
import android.graphics.Typeface
import androidx.compose.ui.text.font.FontFamily
import com.shishobooks.shisho.core.DecodedFonts
import com.shishobooks.shisho.core.ImportedFont
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.ReaderFont
import java.io.File
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The font a footnote's card is set in: the one the book sets around the
 * note reference, as the page draws it, as the web reader's popover takes
 * the book's font. A font the book carries itself isn't installed outside
 * the page, so the next family in the list stands in, and a generic one is
 * the font WebView draws for it. A font chosen in the reader's settings is
 * read from its own file instead, a WOFF2 one decoded first, as Android
 * can't read WOFF2.
 */
object NoteFont {
    /**
     * The family for css, a computed font-family list as getComputedStyle
     * gives it. The page's standard font, for a page that names nothing
     * Android has, is the serif (ReaderPage sets it).
     */
    fun resolve(css: String): FontFamily {
        for (name in css.split(',')) {
            val family = name.trim().trim('"', '\'').lowercase()
            generic(family)?.let { return it }
        }
        return FontFamily.Serif
    }

    private fun generic(family: String): FontFamily? = when (family) {
        "serif" -> FontFamily.Serif
        "sans-serif", "system-ui" -> FontFamily.SansSerif
        "monospace" -> FontFamily.Monospace
        "cursive" -> FontFamily.Cursive
        else -> null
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
                    // Decoded again when the app is installed again, which is when its fonts can change.
                    val installed = File(context.applicationInfo.sourceDir).lastModified()
                    decoded(context).file(face.path.substringAfterLast('/').substringBeforeLast('.'), installed.toString()) {
                        context.assets.open(face.path)
                    }?.let(Typeface::createFromFile)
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

    /** WOFF2 fonts decoded for Android, kept in the app's cache. */
    @Volatile private var decodedFonts: DecodedFonts? = null

    private fun decoded(context: Context): DecodedFonts =
        decodedFonts ?: DecodedFonts(context.cacheDir.resolve("decoded-fonts")).also { decodedFonts = it }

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
