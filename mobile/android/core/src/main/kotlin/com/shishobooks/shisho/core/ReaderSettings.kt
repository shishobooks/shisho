package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import java.math.BigDecimal
import java.math.RoundingMode
import java.util.Locale
import kotlin.math.roundToLong
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.doubleOrNull

/**
 * The ebook reader's display settings, with the web reader's list, names,
 * ranges, defaults, and colors (app/libraries/readerSettings.ts). They're
 * kept per installation, so a phone and a tablet each keep their own, and
 * never reach the server.
 *
 * The theme follows the app's appearance, Light or Dark, until the user
 * picks one. The reader's bars and sheets always take the app's appearance,
 * whatever the page's theme.
 */
data class ReaderSettings(
    val font: ReaderFont = ReaderFont.Book,
    val size: Double = Numeric.Size.defaultValue,
    /** Sets body text at size even where the book sets its own sizes. */
    val forceFontSize: Boolean = false,
    val lineSpacing: Double = Numeric.LineSpacing.defaultValue,
    val horizontalMargin: Double = Numeric.HorizontalMargin.defaultValue,
    val verticalMargin: Double = Numeric.VerticalMargin.defaultValue,
    val justify: Boolean = true,
    val themeChoice: ThemeChoice = ThemeChoice.System,
    val layout: Layout = Layout.Paginated,
    val pages: Pages = Pages.Auto,
    /** The app is in Dark Mode. Not a setting: the reader sets it from the screen, and it isn't kept. */
    val appDark: Boolean = false,
) {
    enum class Theme(val raw: String) {
        Light("light"),
        Sepia("sepia"),
        Dark("dark"),
        Black("black"),
        ;

        /** The web reader's colors. link replaces the book's link colors (Light keeps them); noteLink is a link in a footnote. */
        val colors: ThemeColors
            get() = when (this) {
                Light -> ThemeColors("#111111", "#ffffff", null, "#0645ad")
                Sepia -> ThemeColors("#5b4636", "#f4ecd8", "#8a4b08", "#8a4b08")
                Dark -> ThemeColors("#e8e8e8", "#1a1a1a", "#8ab4f8", "#8ab4f8")
                Black -> ThemeColors("#c8c8c8", "#000000", "#8ab4f8", "#8ab4f8")
            }
    }

    /** A theme's colors, as "#rrggbb". */
    data class ThemeColors(val fg: String, val bg: String, val link: String?, val noteLink: String)

    /** The theme the user picked, or System to follow the app. */
    enum class ThemeChoice(val raw: String) {
        System("system"),
        Light("light"),
        Sepia("sepia"),
        Dark("dark"),
        Black("black"),
        ;

        val theme: Theme? get() = Theme.entries.firstOrNull { it.raw == raw }
    }

    enum class Layout(val raw: String) {
        Paginated("paginated"),
        Scrolled("scrolled"),
    }

    /**
     * How many pages a paginated book shows at once. Auto shows two side by
     * side when the reader is wider than tall and has room for both; One
     * never does.
     */
    enum class Pages(val raw: String) {
        Auto("auto"),
        One("one"),
    }

    /** The settings set by number, each with its range and step. */
    enum class Numeric(
        val range: ClosedFloatingPointRange<Double>,
        val step: Double,
        val defaultValue: Double,
        /** The setting's name in its identifiers and where it's kept, the same on every platform. */
        val identifier: String,
    ) {
        /** The text's base size in CSS pixels; the book's own sizes scale from it. */
        Size(10.0..40.0, 0.5, 16.0, "size"),

        /** A multiple of the font size. */
        LineSpacing(1.0..2.5, 0.05, 1.45, "lineSpacing"),

        /**
         * The space on each side of the text, in CSS pixels, so it's the same
         * on any screen. At least 8: foliate leaves the same space between the
         * two pages of a spread, which would otherwise run together.
         */
        HorizontalMargin(8.0..120.0, 4.0, 32.0, "horizontalMargin"),

        /**
         * The space above and below the text. A scrolled book has it at the
         * start and end of each section, as it runs edge to edge. The web's
         * is 48; the app's readout has room under the page, so the band is a
         * little air.
         */
        VerticalMargin(0.0..120.0, 4.0, 16.0, "verticalMargin"),
        ;

        /** The nearest step in range, without the float noise of 0.05 steps (1.4500000001). */
        fun snapped(value: Double): Double {
            val clamped = value.coerceIn(range)
            return (Math.round(clamped / step) * step * 100).roundToLong() / 100.0
        }

        /** One step up (1) or down (-1), held to the range. */
        fun stepped(value: Double, direction: Int): Double = snapped(value + direction * step)

        /** The value as the web's panel shows it: "16.5 px", "1.50", "32 px". */
        fun text(value: Double): String = when (this) {
            Size -> BigDecimal.valueOf(value).setScale(1, RoundingMode.HALF_EVEN).stripTrailingZeros().toPlainString() + " px"
            LineSpacing -> String.format(Locale.ROOT, "%.2f", value)
            HorizontalMargin, VerticalMargin -> "${Math.round(value)} px"
        }
    }

    /** The theme the page is drawn in. */
    val theme: Theme get() = themeChoice.theme ?: if (appDark) Theme.Dark else Theme.Light

    operator fun get(numeric: Numeric): Double = when (numeric) {
        Numeric.Size -> size
        Numeric.LineSpacing -> lineSpacing
        Numeric.HorizontalMargin -> horizontalMargin
        Numeric.VerticalMargin -> verticalMargin
    }

    /** These settings with numeric set to value, as given: snap it first with [Numeric.snapped]. */
    fun with(numeric: Numeric, value: Double): ReaderSettings = when (numeric) {
        Numeric.Size -> copy(size = value)
        Numeric.LineSpacing -> copy(lineSpacing = value)
        Numeric.HorizontalMargin -> copy(horizontalMargin = value)
        Numeric.VerticalMargin -> copy(verticalMargin = value)
    }

    /**
     * What the page's script styles the book with, as JSON for its apply:
     * every setting, the theme's colors, and the chosen font's faces, or null
     * for the book's own fonts. standardFont, sent by Android only, is the
     * font the page draws Times and a generic serif in ([StandardFont]).
     */
    fun script(font: ReaderFontFace?, standardFont: ReaderFontFace? = null): String {
        val colors = theme.colors
        val fontJson: JsonElement = font?.let(::faceJson) ?: JsonNull
        val standard = standardFont?.let { listOf("standardFont" to faceJson(it)) }.orEmpty()
        return json(
            "theme" to JsonPrimitive(theme.raw), "layout" to JsonPrimitive(layout.raw), "pages" to JsonPrimitive(pages.raw),
            "fg" to JsonPrimitive(colors.fg), "bg" to JsonPrimitive(colors.bg), "link" to (colors.link?.let(::JsonPrimitive) ?: JsonNull),
            "size" to JsonPrimitive(size), "forceFontSize" to JsonPrimitive(forceFontSize), "lineSpacing" to JsonPrimitive(lineSpacing),
            "horizontalMargin" to JsonPrimitive(horizontalMargin), "verticalMargin" to JsonPrimitive(verticalMargin),
            "justify" to JsonPrimitive(justify), "font" to fontJson, *standard.toTypedArray(),
        ).toString()
    }

    private fun faceJson(face: ReaderFontFace): JsonObject {
        val entries = listOf(
            "family" to JsonPrimitive(face.family), "fallback" to JsonPrimitive(face.fallback),
            "faces" to JsonArray(
                face.faces.map {
                    json("src" to JsonPrimitive(it.src), "format" to JsonPrimitive(it.format), "weight" to JsonPrimitive(it.weight), "style" to JsonPrimitive(it.style))
                },
            ),
        ) + if (face.aliases.isEmpty()) emptyList() else listOf("aliases" to JsonArray(face.aliases.map(::JsonPrimitive)))
        return json(*entries.toTypedArray())
    }

    /**
     * Whether the page looks different after a change from old. The app's
     * appearance changing under a chosen theme changes nothing on it. A new
     * font always does: an imported font removed as it's unchosen is already
     * gone from the fonts, so both scripts would leave it out. base is where
     * the page loads the app's files from ([ReaderFonts.face]).
     */
    fun restyles(old: ReaderSettings, imported: List<ImportedFont>, base: String): Boolean =
        font != old.font || script(ReaderFonts.face(font, imported, base)) != old.script(ReaderFonts.face(old.font, imported, base))

    /** These settings, as they're kept. The app's appearance isn't a setting and isn't kept. */
    fun encoded(): String = JsonObject(
        mapOf(
            "font" to JsonPrimitive(font.raw), "size" to JsonPrimitive(size), "forceFontSize" to JsonPrimitive(forceFontSize),
            "lineSpacing" to JsonPrimitive(lineSpacing), "horizontalMargin" to JsonPrimitive(horizontalMargin),
            "verticalMargin" to JsonPrimitive(verticalMargin), "justify" to JsonPrimitive(justify), "themeChoice" to JsonPrimitive(themeChoice.raw),
            "layout" to JsonPrimitive(layout.raw), "pages" to JsonPrimitive(pages.raw),
        ),
    ).toString()

    /** Keeps these settings on this installation. */
    fun save(settings: Settings) = settings.set(KEY, encoded())

    companion object {
        /** Where they're kept, the same for every account on the installation. */
        const val KEY = "reader.settings"

        /** Whether both readers' readouts count the book's pages left rather than the chapter's, kept for every account on the device. */
        const val PAGES_LEFT_IN_BOOK_KEY = "reader.pagesLeftInBook"

        fun load(settings: Settings): ReaderSettings = decode(settings.string(KEY))

        /**
         * Settings as kept, each on its own, so one a kept copy lacks, as
         * from an earlier build, or holds a value this build can't use,
         * takes its default without losing the others. Earlier builds kept
         * `margins`, a percentage of the page's width, which has no size in
         * pixels, so it's left behind.
         */
        fun decode(json: String?): ReaderSettings {
            val kept = try {
                json?.let { ShishoJson.parseToJsonElement(it) as? JsonObject }
            } catch (_: SerializationException) {
                null
            } ?: return ReaderSettings()
            fun string(key: String) = (kept[key] as? JsonPrimitive)?.takeIf { it.isString }?.content
            fun boolean(key: String) = (kept[key] as? JsonPrimitive)?.takeIf { !it.isString }?.booleanOrNull
            // Out of range falls back rather than clamping, as the web's
            // does: a value from nowhere isn't a reader's choice.
            fun number(numeric: Numeric) = (kept[numeric.identifier] as? JsonPrimitive)?.takeIf { !it.isString }?.doubleOrNull
                ?.takeIf { it.isFinite() && it in numeric.range }?.let(numeric::snapped) ?: numeric.defaultValue
            return ReaderSettings(
                font = string("font")?.let(ReaderFont::parse) ?: ReaderFont.Book,
                size = number(Numeric.Size),
                forceFontSize = boolean("forceFontSize") ?: false,
                lineSpacing = number(Numeric.LineSpacing),
                horizontalMargin = number(Numeric.HorizontalMargin),
                verticalMargin = number(Numeric.VerticalMargin),
                justify = boolean("justify") ?: true,
                themeChoice = string("themeChoice")?.let { raw -> ThemeChoice.entries.firstOrNull { it.raw == raw } } ?: ThemeChoice.System,
                layout = string("layout")?.let { raw -> Layout.entries.firstOrNull { it.raw == raw } } ?: Layout.Paginated,
                pages = string("pages")?.let { raw -> Pages.entries.firstOrNull { it.raw == raw } } ?: Pages.Auto,
            )
        }

        /** An object with its keys sorted, as the page's script has always been sent. */
        private fun json(vararg entries: Pair<String, JsonElement>): JsonObject = JsonObject(sortedMapOf(*entries))
    }
}
