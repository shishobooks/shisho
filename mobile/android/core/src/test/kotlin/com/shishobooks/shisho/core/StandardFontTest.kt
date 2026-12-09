package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The serif Android's reader draws a book in where iOS and the web draw
 * Times: Tinos, which matches Times New Roman's widths, for a book that
 * names no font, a generic serif, or Times by name.
 */
class StandardFontTest {
    private val base = "https://reader.shisho"

    @Test
    fun theFaceIsTinosInFourStylesForTimesByName() {
        val face = StandardFont.face(base)
        assertEquals("Tinos", face.family)
        assertEquals("serif", face.fallback)
        assertEquals(listOf("Times New Roman", "Times"), face.aliases)
        assertEquals(
            listOf(
                ReaderFontFace.Face("$base/fonts/tinos/Tinos-Regular.woff2", "woff2", "normal", "normal"),
                ReaderFontFace.Face("$base/fonts/tinos/Tinos-Italic.woff2", "woff2", "normal", "italic"),
                ReaderFontFace.Face("$base/fonts/tinos/Tinos-Bold.woff2", "woff2", "bold", "normal"),
                ReaderFontFace.Face("$base/fonts/tinos/Tinos-BoldItalic.woff2", "woff2", "bold", "italic"),
            ),
            face.faces,
        )
    }

    /** The page gets it beside the chosen font, which still replaces it when there's one. */
    @Test
    fun thePageGetsTheStandardFontWithTheSettings() {
        val json = ShishoJson.parseToJsonElement(ReaderSettings().script(null, StandardFont.face(base))).jsonObject
        val standard = json.getValue("standardFont").jsonObject
        assertEquals("Tinos", standard["family"]?.jsonPrimitive?.content)
        assertEquals(listOf("Times New Roman", "Times"), standard.getValue("aliases").jsonArray.map { it.jsonPrimitive.content })
        assertEquals(4, (standard.getValue("faces") as JsonArray).size)
        // Without one, as the iOS app sends them, the page keeps the browser's own.
        assertNull(ShishoJson.parseToJsonElement(ReaderSettings().script(null)).jsonObject["standardFont"])
    }

    /**
     * A footnote's card takes the font around the reference, as the page
     * computes it: the first name the app can draw. A serif, Times, or a
     * book's own font the card can't load is Tinos, as on the page.
     */
    @Test
    fun aNotesFontIsTheFirstTheCardCanDraw() {
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily("Tinos, serif"))
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily("Georgia, Tinos, serif"))
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily("\"Times New Roman\", Times, serif"))
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily("serif"))
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily("\"Book Embedded\""))
        assertEquals(NoteFamily.Standard, StandardFont.noteFamily(""))
        assertEquals(NoteFamily.SansSerif, StandardFont.noteFamily("\"Book Embedded\", Helvetica, sans-serif"))
        assertEquals(NoteFamily.SansSerif, StandardFont.noteFamily("system-ui"))
        assertEquals(NoteFamily.Monospace, StandardFont.noteFamily("Courier, monospace"))
        assertEquals(NoteFamily.Cursive, StandardFont.noteFamily("cursive"))
    }
}
