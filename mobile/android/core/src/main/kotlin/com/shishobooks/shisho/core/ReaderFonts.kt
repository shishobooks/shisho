package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import java.io.File
import java.io.IOException
import java.io.InputStream
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * The font a book is read in: its own, a bundled one, or one imported from
 * the device's files. Kept as the web reader keeps it
 * (app/libraries/readerSettings.ts): "book", a bundled font's id, or
 * "imported:" and the imported font's id.
 */
sealed interface ReaderFont {
    val raw: String

    data object Book : ReaderFont {
        override val raw = "book"
    }

    data class Bundled(val font: BundledFont) : ReaderFont {
        override val raw: String get() = font.raw
    }

    data class Imported(val id: Int) : ReaderFont {
        override val raw: String get() = "$IMPORTED_PREFIX$id"
    }

    companion object {
        private const val IMPORTED_PREFIX = "imported:"

        /** The font raw names, or null for one this build doesn't know. */
        fun parse(raw: String): ReaderFont? {
            if (raw == "book") return Book
            BundledFont.entries.firstOrNull { it.raw == raw }?.let { return Bundled(it) }
            if (raw.startsWith(IMPORTED_PREFIX)) {
                raw.removePrefix(IMPORTED_PREFIX).toIntOrNull()?.let { return Imported(it) }
            }
            return null
        }
    }
}

/**
 * The fonts the app carries for the reader, the web reader's own files
 * (app/assets/fonts), in its order. All are under the SIL Open Font License,
 * bundled unmodified under their own names with their licenses beside them.
 */
enum class BundledFont(val raw: String, val displayName: String, val fallback: String) {
    Libron("libron", "Libron", "serif"),
    Literata("literata", "Literata", "serif"),
    AtkinsonHyperlegible("atkinson-hyperlegible", "Atkinson Hyperlegible", "sans-serif"),
    NotoSerif("noto-serif", "Noto Serif", "serif"),
    NotoSans("noto-sans", "Noto Sans", "sans-serif"),
    OpenDyslexic("opendyslexic", "OpenDyslexic", "sans-serif"),
    ;

    data class Face(
        /** The file among the app's assets, under fonts/. */
        val path: String,
        val format: String,
        /** A range for a variable font. */
        val weight: String,
        val style: String,
    )

    val faces: List<Face>
        get() = when (this) {
            Libron -> fourStyles("Libron-Regular.woff2", "Libron-Italic.woff2", "Libron-Bold.woff2", "Libron-BoldItalic.woff2")
            Literata -> variable("woff2", "200 900", "Literata-Variable.woff2", "Literata-Italic-Variable.woff2")
            AtkinsonHyperlegible -> fourStyles(
                "AtkinsonHyperlegible-Regular.woff2", "AtkinsonHyperlegible-Italic.woff2", "AtkinsonHyperlegible-Bold.woff2",
                "AtkinsonHyperlegible-BoldItalic.woff2",
            )
            NotoSerif -> variable("truetype", "100 900", "NotoSerif-Variable.ttf", "NotoSerif-Italic-Variable.ttf")
            NotoSans -> variable("truetype", "100 900", "NotoSans-Variable.ttf", "NotoSans-Italic-Variable.ttf")
            OpenDyslexic -> fourStyles(
                "OpenDyslexic-Regular.woff2", "OpenDyslexic-Italic.woff2", "OpenDyslexic-Bold.woff2", "OpenDyslexic-Bold-Italic.woff2",
            )
        }

    private fun fourStyles(vararg files: String): List<Face> =
        files.zip(listOf("normal" to "normal", "normal" to "italic", "bold" to "normal", "bold" to "italic")) { file, (weight, style) ->
            Face("fonts/$raw/$file", "woff2", weight, style)
        }

    private fun variable(format: String, weight: String, vararg files: String): List<Face> =
        files.zip(listOf("normal", "italic")) { file, style -> Face("fonts/$raw/$file", format, weight, style) }
}

/**
 * A font other than the book's, as the page declares it: the family to set,
 * what stands in while it loads, its faces at the reader's own addresses,
 * and other names it's declared under.
 */
data class ReaderFontFace(val family: String, val fallback: String, val faces: List<Face>, val aliases: List<String> = emptyList()) {
    data class Face(val src: String, val format: String, val weight: String, val style: String)
}

/**
 * The serif Android's reader draws a book in where the iOS app and the web
 * reader draw Times: for a book that names no font, a generic serif, and
 * Times by name. Android has no Times, and WebView's own serif is Noto
 * Serif, much wider, so a book drew in a different face and broke its lines
 * elsewhere. Tinos matches Times New Roman's widths. It's bundled for Android
 * only (app/fonts in the Android app), under the SIL Open Font License.
 */
object StandardFont {
    const val FAMILY = "Tinos"

    /** The names a book gives Times, which Tinos stands in for. */
    val aliases = listOf("Times New Roman", "Times")

    /** The faces among the app's assets, under fonts/. */
    val faces: List<BundledFont.Face> =
        listOf("Regular" to ("normal" to "normal"), "Italic" to ("normal" to "italic"), "Bold" to ("bold" to "normal"), "BoldItalic" to ("bold" to "italic"))
            .map { (name, weightStyle) -> BundledFont.Face("fonts/tinos/Tinos-$name.woff2", "woff2", weightStyle.first, weightStyle.second) }

    /** The font as the page declares it, base being where the page loads the app's files from. */
    fun face(base: String): ReaderFontFace =
        ReaderFontFace(FAMILY, "serif", faces.map { ReaderFontFace.Face("$base/${it.path}", it.format, it.weight, it.style) }, aliases)

    /**
     * The family a footnote's card is set in for css, the font-family list
     * the page computed around the note's reference: the first name the card
     * can draw. A book's own font isn't installed outside the page, so the
     * next name stands in; a serif, Times, and a list with nothing the card
     * can draw are Tinos, as on the page.
     */
    fun noteFamily(css: String): NoteFamily {
        for (name in css.split(',')) {
            when (name.trim().trim('"', '\'').lowercase()) {
                "serif", FAMILY.lowercase(), in aliases.map(String::lowercase) -> return NoteFamily.Standard
                "sans-serif", "system-ui" -> return NoteFamily.SansSerif
                "monospace" -> return NoteFamily.Monospace
                "cursive" -> return NoteFamily.Cursive
            }
        }
        return NoteFamily.Standard
    }
}

/** The families a footnote's card can be set in, as the app draws them: Tinos, or the system's own for the other generic families. */
enum class NoteFamily { Standard, SansSerif, Monospace, Cursive }

/** A font imported from the device's files, kept on this device. */
@Serializable
data class ImportedFont(
    /** Grows with each import, so fonts list in the order they were added. */
    val id: Int,
    /** The file's name without its extension. */
    val name: String,
    val format: Format,
) {
    @Serializable
    enum class Format(val raw: String) {
        @SerialName("truetype")
        Truetype("truetype"),

        @SerialName("opentype")
        Opentype("opentype"),

        @SerialName("woff2")
        Woff2("woff2"),
        ;

        companion object {
            /** The format a file's extension names, or null for one that isn't a font the reader takes. */
            fun fromExtension(extension: String): Format? = when (extension.lowercase()) {
                "ttf" -> Truetype
                "otf" -> Opentype
                "woff2" -> Woff2
                else -> null
            }
        }
    }
}

/** A font file the reader refused, and why, for the app to say. */
sealed class FontImportError(val fileName: String) : Exception("$fileName: refused") {
    /** Not a TTF, OTF, or WOFF2 file. */
    class WrongType(fileName: String) : FontImportError(fileName)

    /** Over [ImportedFontStore.LARGEST_FONT]. */
    class TooLarge(fileName: String) : FontImportError(fileName)

    class Unreadable(fileName: String) : FontImportError(fileName)

    /** Named like a font, but not one the reader can use. */
    class NotAFont(fileName: String) : FontImportError(fileName)

    class NotSaved(fileName: String) : FontImportError(fileName)

    override fun equals(other: Any?): Boolean = other != null && other.javaClass == javaClass && (other as FontImportError).fileName == fileName

    override fun hashCode(): Int = javaClass.hashCode() * 31 + fileName.hashCode()

    override fun toString(): String = "${javaClass.simpleName}($fileName)"
}

object ReaderFonts {
    /**
     * The font's name as the settings show it, or null for the book's own
     * fonts, which the app names. An imported font that's gone is the
     * book's, which is what the page uses.
     */
    fun name(font: ReaderFont, imported: List<ImportedFont>): String? = when (font) {
        ReaderFont.Book -> null
        is ReaderFont.Bundled -> font.font.displayName
        is ReaderFont.Imported -> imported.firstOrNull { it.id == font.id }?.name
    }

    /**
     * The faces the page declares for a font setting, or null to keep the
     * book's own fonts, as when an imported font chosen earlier is gone.
     * base is the address the reader's page loads the app's files from, with
     * no slash at its end.
     */
    fun face(font: ReaderFont, imported: List<ImportedFont>, base: String): ReaderFontFace? = when (font) {
        ReaderFont.Book -> null
        is ReaderFont.Bundled -> ReaderFontFace(
            font.font.displayName, font.font.fallback, font.font.faces.map { ReaderFontFace.Face("$base/${it.path}", it.format, it.weight, it.style) },
        )
        // Named by id, so a file named like a bundled font can't take its place.
        is ReaderFont.Imported -> imported.firstOrNull { it.id == font.id }?.let { match ->
            ReaderFontFace(
                "Imported Font ${font.id}", "serif",
                listOf(ReaderFontFace.Face(ImportedFontStore.url(base, match.id), match.format.raw, "normal", "normal")),
            )
        }
    }
}

/**
 * The fonts imported from the device's files, kept in the app's own storage
 * on this device, never uploaded, for every account on it.
 *
 * isFont judges whether a file the user picked is a font the reader can use:
 * by default, whether it starts as a TrueType, OpenType, or WOFF2 file does,
 * which the app can make stricter with Android's own font loader.
 */
class ImportedFontStore(private val folder: File, private val isFont: (File) -> Boolean = ::looksLikeFont) {
    @Serializable
    private data class Index(@SerialName("nextID") val nextId: Int, val fonts: List<ImportedFont>)

    private val lock = Any()
    private val list = MutableStateFlow<List<ImportedFont>>(emptyList())
    private var nextId = 1

    /** The fonts kept, in the order they were imported. */
    val fonts: StateFlow<List<ImportedFont>> = list.asStateFlow()

    init {
        try {
            val index = ShishoJson.decodeFromString(Index.serializer(), indexFile.readText())
            list.value = index.fonts
            nextId = index.nextId
        } catch (_: IOException) {
            // None imported yet.
        } catch (_: IllegalArgumentException) {
            // An index this build can't read keeps nothing.
        }
    }

    private val indexFile: File get() = File(folder, "fonts.json")

    private fun fontFile(id: Int) = File(folder, "$id.font")

    /** The font's file, or null once it's removed. */
    fun file(id: Int): File? = fontFile(id).takeIf { file -> list.value.any { it.id == id } && file.exists() }

    /**
     * Keeps a font file the user picked, after checking it's a font the
     * reader can use. size is the file's size when the system says it, so a
     * huge file is never read in; open reads it.
     */
    fun importFont(fileName: String, size: Long?, open: () -> InputStream): ImportedFont = synchronized(lock) {
        val format = ImportedFont.Format.fromExtension(fileName.substringAfterLast('.', "")) ?: throw FontImportError.WrongType(fileName)
        if (size != null && size > LARGEST_FONT) throw FontImportError.TooLarge(fileName)
        val font = ImportedFont(nextId, fileName.substringBeforeLast('.'), format)
        val file = fontFile(font.id)
        try {
            folder.mkdirs()
            val tooLarge = try {
                open().use { input -> copyUpTo(input, file) }
            } catch (_: IOException) {
                throw FontImportError.Unreadable(fileName)
            } catch (_: SecurityException) {
                throw FontImportError.Unreadable(fileName)
            }
            // The page and the footnote card each load the whole file.
            if (tooLarge) throw FontImportError.TooLarge(fileName)
            if (!isFont(file)) throw FontImportError.NotAFont(fileName)
            try {
                save(Index(nextId + 1, list.value + font))
            } catch (_: IOException) {
                throw FontImportError.NotSaved(fileName)
            }
        } catch (error: FontImportError) {
            file.delete()
            throw error
        }
        nextId += 1
        list.value += font
        font
    }

    /** Removes the font, returning whether it did. It's kept when the list can't be saved, or the list would name a font whose file is gone. */
    fun remove(id: Int): Boolean = synchronized(lock) {
        val remaining = list.value.filter { it.id != id }
        if (remaining.size == list.value.size) return false
        try {
            save(Index(nextId, remaining))
        } catch (_: IOException) {
            return false
        }
        fontFile(id).delete()
        list.value = remaining
        true
    }

    /** Copies input into file, stopping past [LARGEST_FONT]; true when it was larger. */
    private fun copyUpTo(input: InputStream, file: File): Boolean = file.outputStream().use { output ->
        var total = 0L
        val buffer = ByteArray(64 * 1024)
        var read = input.read(buffer)
        while (read >= 0 && total + read <= LARGEST_FONT) {
            output.write(buffer, 0, read)
            total += read
            read = input.read(buffer)
        }
        read >= 0
    }

    private fun save(index: Index) {
        folder.mkdirs()
        val temporary = File(folder, "fonts.json.tmp")
        temporary.writeText(ShishoJson.encodeToString(Index.serializer(), index))
        if (!temporary.renameTo(indexFile)) throw IOException("couldn't replace the font list")
    }

    companion object {
        /** The largest font file it keeps: a font for Chinese, Japanese, or Korean runs to tens of megabytes. */
        const val LARGEST_FONT = 50 * 1024 * 1024

        /** Where the page fetches an imported font from, under base, the address the reader's page loads the app's files from. */
        fun url(base: String, id: Int): String = "$base/imported-fonts/$id"

        /** Whether a file starts as a TrueType, OpenType, WOFF2, or font collection file does. */
        fun looksLikeFont(file: File): Boolean {
            val head = ByteArray(4)
            val read = try {
                file.inputStream().use { input ->
                    var count = 0
                    while (count < head.size) {
                        val n = input.read(head, count, head.size - count)
                        if (n < 0) break
                        count += n
                    }
                    count
                }
            } catch (_: IOException) {
                return false
            }
            if (read < head.size) return false
            val tag = String(head, Charsets.ISO_8859_1)
            return tag == "\u0000\u0001\u0000\u0000" || tag == "true" || tag == "OTTO" || tag == "wOF2" || tag == "ttcf"
        }
    }
}
