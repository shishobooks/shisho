package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.core.ReaderSettings.Numeric
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The reader's display settings: the web reader's list, names, ranges, and
 * defaults (app/libraries/readerSettings.ts), kept per installation.
 */
class ReaderSettingsTest {
    private val base = "https://reader.shisho"

    @Test
    fun systemMatchesTheAppsAppearance() {
        val settings = ReaderSettings()
        assertEquals(ReaderSettings.ThemeChoice.System, settings.themeChoice)
        assertEquals(ReaderSettings.Theme.Light, settings.copy(appDark = false).theme)
        assertEquals(ReaderSettings.Theme.Dark, settings.copy(appDark = true).theme)
    }

    @Test
    fun aChosenThemeStaysWhateverTheAppearance() {
        val settings = ReaderSettings(themeChoice = ReaderSettings.ThemeChoice.Sepia, appDark = true)
        assertEquals(ReaderSettings.Theme.Sepia, settings.theme)
        assertEquals(ReaderSettings.Theme.Light, settings.copy(themeChoice = ReaderSettings.ThemeChoice.Light).theme)
    }

    /** The web reader's defaults, but for the vertical margins: the app's readout has room under the page, so its band starts smaller. */
    @Test
    fun theDefaultsAreTheWebReaders() {
        val settings = ReaderSettings()
        assertEquals(ReaderFont.Book, settings.font)
        assertEquals(16.0, settings.size)
        assertFalse(settings.forceFontSize)
        assertEquals(1.45, settings.lineSpacing)
        assertEquals(32.0, settings.horizontalMargin)
        assertEquals(16.0, settings.verticalMargin)
        assertTrue(settings.justify)
        assertEquals(ReaderSettings.Layout.Paginated, settings.layout)
        assertEquals(ReaderSettings.Pages.Auto, settings.pages)
    }

    /** Each number has the web's range and step. */
    @Test
    fun theRangesAreTheWebReaders() {
        assertEquals(10.0..40.0, Numeric.Size.range)
        assertEquals(0.5, Numeric.Size.step)
        assertEquals(1.0..2.5, Numeric.LineSpacing.range)
        assertEquals(0.05, Numeric.LineSpacing.step)
        assertEquals(8.0..120.0, Numeric.HorizontalMargin.range)
        assertEquals(4.0, Numeric.HorizontalMargin.step)
        assertEquals(0.0..120.0, Numeric.VerticalMargin.range)
        assertEquals(4.0, Numeric.VerticalMargin.step)
    }

    /** The minus and plus buttons move one step, held to the range, and land on the step exactly, without 0.05's float noise. */
    @Test
    fun aSteppedValueStaysOnTheStepAndInRange() {
        assertEquals(16.5, Numeric.Size.stepped(16.0, 1))
        assertEquals(10.0, Numeric.Size.stepped(10.0, -1))
        assertEquals(40.0, Numeric.Size.stepped(40.0, 1))
        assertEquals(1.5, Numeric.LineSpacing.stepped(1.45, 1))
        assertEquals(1.4, Numeric.LineSpacing.stepped(1.45, -1))
        assertEquals(36.0, Numeric.HorizontalMargin.stepped(32.0, 1))
        assertEquals(120.0, Numeric.HorizontalMargin.stepped(120.0, 1))
        assertEquals(0.0, Numeric.VerticalMargin.stepped(0.0, -1))
    }

    /** A slider's value lands on the nearest step. */
    @Test
    fun aSliderValueSnapsToTheNearestStep() {
        assertEquals(1.5, Numeric.LineSpacing.snapped(1.4999999))
        assertEquals(17.5, Numeric.Size.snapped(17.3))
        assertEquals(32.0, Numeric.HorizontalMargin.snapped(33.0))
        assertEquals(0.0, Numeric.VerticalMargin.snapped(-3.0))
    }

    /** How each number reads, as the web's panel shows it. */
    @Test
    fun theValuesReadAsTheWebShowsThem() {
        assertEquals("16.5 px", Numeric.Size.text(16.5))
        assertEquals("16 px", Numeric.Size.text(16.0))
        assertEquals("1.50", Numeric.LineSpacing.text(1.5))
        assertEquals("32 px", Numeric.HorizontalMargin.text(32.0))
        assertEquals("0 px", Numeric.VerticalMargin.text(0.0))
    }

    /** Each setting's name in its identifiers, the same on every platform. */
    @Test
    fun theNumbersAreNamedAsOnIos() {
        assertEquals(listOf("size", "lineSpacing", "horizontalMargin", "verticalMargin"), Numeric.entries.map { it.identifier })
    }

    @Test
    fun aNumberIsReadAndSetByItsKind() {
        val settings = ReaderSettings().with(Numeric.LineSpacing, 1.8)
        assertEquals(1.8, settings[Numeric.LineSpacing])
        assertEquals(16.0, settings[Numeric.Size])
    }

    /** Fonts are kept as the web keeps them: "book", a bundled font's id, or "imported:" and the imported font's id. */
    @Test
    fun fontsAreKeptAsTheWebKeepsThem() {
        assertEquals("book", ReaderFont.Book.raw)
        assertEquals("atkinson-hyperlegible", ReaderFont.Bundled(BundledFont.AtkinsonHyperlegible).raw)
        assertEquals("imported:3", ReaderFont.Imported(3).raw)
        assertEquals(ReaderFont.Bundled(BundledFont.OpenDyslexic), ReaderFont.parse("opendyslexic"))
        assertEquals(ReaderFont.Imported(12), ReaderFont.parse("imported:12"))
        assertNull(ReaderFont.parse("imported:"))
        assertNull(ReaderFont.parse("comic-sans"))
    }

    @Test
    fun everySettingIsKept() {
        val store = MemorySettings()
        val settings = ReaderSettings(
            font = ReaderFont.Imported(4), size = 21.5, forceFontSize = true, lineSpacing = 1.8, horizontalMargin = 56.0, verticalMargin = 40.0,
            justify = false, themeChoice = ReaderSettings.ThemeChoice.Black, layout = ReaderSettings.Layout.Scrolled,
            pages = ReaderSettings.Pages.One, appDark = true,
        )
        settings.save(store)
        val loaded = ReaderSettings.load(store)
        // The app's appearance isn't a setting.
        assertFalse(loaded.appDark)
        assertEquals(settings, loaded.copy(appDark = true))
    }

    /** Earlier builds kept one margin as a percentage of the page's width, which has no size in pixels to carry over. */
    @Test
    fun aKeptPercentageMarginStartsTheMarginsOver() {
        val store = MemorySettings()
        store.set(ReaderSettings.KEY, """{"margins":12,"size":20}""")
        val older = ReaderSettings.load(store)
        assertEquals(32.0, older.horizontalMargin)
        assertEquals(16.0, older.verticalMargin)
        assertEquals(20.0, older.size)
    }

    /**
     * A kept copy lacking a setting, or holding one this build can't use,
     * takes that setting's default and keeps the others, so a setting that
     * later gains or loses an option never breaks the reader.
     */
    @Test
    fun aSettingThatCantBeUsedTakesItsDefaultAlone() {
        val store = MemorySettings()
        store.set(ReaderSettings.KEY, """{"theme":"sepia","layout":"scrolled"}""")
        val older = ReaderSettings.load(store)
        assertEquals(ReaderSettings.ThemeChoice.System, older.themeChoice)
        assertEquals(ReaderSettings.Layout.Scrolled, older.layout)
        assertEquals(16.0, older.size)

        store.set(
            ReaderSettings.KEY,
            """
            {"font":"comic-sans","size":80,"lineSpacing":"wide","horizontalMargin":33,"verticalMargin":200,"justify":"yes",
             "themeChoice":"neon","layout":"scrolled","pages":"three","forceFontSize":true}
            """,
        )
        val odd = ReaderSettings.load(store)
        assertEquals(ReaderFont.Book, odd.font)
        assertEquals(16.0, odd.size)
        assertEquals(1.45, odd.lineSpacing)
        // In range, so it's kept, on the nearest step.
        assertEquals(32.0, odd.horizontalMargin)
        assertEquals(16.0, odd.verticalMargin)
        assertTrue(odd.justify)
        assertEquals(ReaderSettings.ThemeChoice.System, odd.themeChoice)
        assertEquals(ReaderSettings.Layout.Scrolled, odd.layout)
        assertEquals(ReaderSettings.Pages.Auto, odd.pages)
        assertTrue(odd.forceFontSize)

        store.set(ReaderSettings.KEY, "not json")
        assertEquals(ReaderSettings(), ReaderSettings.load(store))
    }

    /** What the page styles the book with: the web reader's settings, the theme's colors, and the chosen font's faces at the reader's own addresses. */
    @Test
    fun thePageGetsEverySettingAndTheFontsFaces() {
        val settings = ReaderSettings(
            font = ReaderFont.Bundled(BundledFont.Libron), size = 18.0, forceFontSize = true, lineSpacing = 1.6, horizontalMargin = 44.0,
            verticalMargin = 24.0, justify = false, themeChoice = ReaderSettings.ThemeChoice.Sepia, pages = ReaderSettings.Pages.One,
        )
        val face = ReaderFonts.face(settings.font, emptyList(), base)
        val json = ShishoJson.parseToJsonElement(settings.script(face)).jsonObject
        assertEquals("sepia", json["theme"]?.jsonPrimitive?.content)
        assertEquals("#5b4636", json["fg"]?.jsonPrimitive?.content)
        assertEquals("#f4ecd8", json["bg"]?.jsonPrimitive?.content)
        assertEquals("#8a4b08", json["link"]?.jsonPrimitive?.content)
        assertEquals(18.0, json["size"]?.jsonPrimitive?.double)
        assertEquals(true, json["forceFontSize"]?.jsonPrimitive?.boolean)
        assertEquals(1.6, json["lineSpacing"]?.jsonPrimitive?.double)
        assertEquals(44.0, json["horizontalMargin"]?.jsonPrimitive?.double)
        assertEquals(24.0, json["verticalMargin"]?.jsonPrimitive?.double)
        assertEquals(false, json["justify"]?.jsonPrimitive?.boolean)
        assertEquals("paginated", json["layout"]?.jsonPrimitive?.content)
        assertEquals("one", json["pages"]?.jsonPrimitive?.content)
        val font = json.getValue("font").jsonObject
        assertEquals("Libron", font["family"]?.jsonPrimitive?.content)
        assertEquals("serif", font["fallback"]?.jsonPrimitive?.content)
        val faces = font.getValue("faces") as JsonArray
        assertEquals(4, faces.size)
        assertEquals("$base/fonts/libron/Libron-Regular.woff2", faces[0].jsonObject["src"]?.jsonPrimitive?.content)
        assertEquals("woff2", faces[0].jsonObject["format"]?.jsonPrimitive?.content)

        val bookFont = ShishoJson.parseToJsonElement(ReaderSettings().script(null)).jsonObject
        assertEquals(JsonNull, bookFont["font"])
        // Light keeps the book's own link colors.
        assertEquals(JsonNull, bookFont["link"])
    }

    /** The theme's colors are the web reader's, a footnote's links included. */
    @Test
    fun theThemesAreTheWebReaders() {
        assertEquals(ReaderSettings.ThemeColors("#111111", "#ffffff", null, "#0645ad"), ReaderSettings.Theme.Light.colors)
        assertEquals(ReaderSettings.ThemeColors("#e8e8e8", "#1a1a1a", "#8ab4f8", "#8ab4f8"), ReaderSettings.Theme.Dark.colors)
        assertEquals(ReaderSettings.ThemeColors("#c8c8c8", "#000000", "#8ab4f8", "#8ab4f8"), ReaderSettings.Theme.Black.colors)
    }

    /**
     * A change restyles the page when the page would look different: not for
     * the app's appearance under a chosen theme, but always for a new font,
     * even an imported one removed as it's unchosen, which is gone from the
     * fonts both before and after.
     */
    @Test
    fun whatRestylesThePage() {
        val dark = ReaderSettings(themeChoice = ReaderSettings.ThemeChoice.Sepia)
        assertFalse(dark.copy(appDark = true).restyles(dark, emptyList(), base))

        assertTrue(ReaderSettings(appDark = true).restyles(ReaderSettings(), emptyList(), base))

        val removed = ReaderSettings(font = ReaderFont.Imported(3))
        assertTrue(ReaderSettings().restyles(removed, emptyList(), base))

        assertTrue(ReaderSettings(size = 18.0).restyles(ReaderSettings(), emptyList(), base))
    }
}
