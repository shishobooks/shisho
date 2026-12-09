package com.shishobooks.shisho.core

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * Something the app ships whose license asks to be passed on, with the texts
 * the Acknowledgements screen shows for it: paths in the app's assets, shown
 * one after another. license is its SPDX id, or several joined.
 */
data class Acknowledgement(val name: String, val version: String?, val license: String, val texts: List<String>)

/** A heading on the Acknowledgements screen, which the app names. */
enum class AcknowledgementSection { Fonts, Icons, Libraries }

/**
 * What the Acknowledgements screen lists, from what the build bundles rather
 * than a list kept by hand where it can: the libraries the AboutLibraries
 * plugin records for the variant, and the license files the builds of the
 * fonts, FFmpeg, the reader, and the Lucide icons copy in. A library's
 * license text is licenses/<SPDX id>.txt in the assets; the app's build fails on a license
 * the plugin allows with no text there (checkLicenseTexts), and on a font,
 * script, or native library in the APK that neither a Maven library nor a
 * claim in checkAcknowledged (app/build.gradle.kts) accounts for.
 */
object Acknowledgements {
    val ffmpeg = Acknowledgement("FFmpeg", null, "LGPL-2.1-or-later", listOf("licenses/ffmpeg/NOTICE", "licenses/ffmpeg/COPYING.LGPLv2.1"))

    /** The icons' drawings, from lucide-react; Feather's for the ones drawn from it (android:icons). */
    val lucide = Acknowledgement("Lucide", null, "ISC, MIT", listOf("licenses/lucide/LICENSE"))

    /**
     * The web reader's foliate-js, which lays out Reflowable Files (ADR
     * 0026), and the libraries vendored into it, as the iOS app lists them:
     * each license is read where the build copies it in, beside the scripts.
     * zip.js carries SJCL's code for encrypted archives, under SJCL's own
     * license. checkAcknowledged (app/build.gradle.kts) claims their files.
     */
    val reader = listOf(
        Acknowledgement("fflate", null, "MIT", listOf("foliate/vendor/fflate.LICENSE")),
        Acknowledgement("foliate-js", null, "MIT", listOf("foliate/LICENSE")),
        Acknowledgement("zip.js", null, "BSD-3-Clause, BSD-2-Clause", listOf("foliate/vendor/zip.js.LICENSE", "foliate/vendor/zip.js.sjcl.LICENSE")),
    )

    /** Where the build copies each font's license, as <Font>-OFL.txt. */
    const val FONTS = "licenses/fonts"

    // OkHttp ships it in its own assets, under a license of its own, which
    // asks that its notice say where the list's source is.
    private val publicSuffixList = Acknowledgement("Public Suffix List", null, "MPL-2.0", listOf("licenses/publicsuffix/NOTICE", text("MPL-2.0")))

    private val json = Json { ignoreUnknownKeys = true }

    /**
     * Libraries whose license asks for their copyright line, as MIT does,
     * which the plugin doesn't record and a license's shared text can't
     * hold: the name to show, and the line, a path in the assets shown
     * before the license, by the library's Maven id. The build allows such a
     * license only for the libraries named with it (allowedLicensesMap in
     * app/build.gradle.kts), each of which needs one here.
     */
    private val copyrights = mapOf(
        "org.brotli:dec" to ("Brotli" to "licenses/brotli/NOTICE"),
    )

    /** The copyright lines' paths in the assets. */
    val notices: List<String> get() = copyrights.values.map { it.second }

    /**
     * Each section the screen shows, in order, as the iOS app has them:
     * the fonts in fonts, the names in [FONTS]; the icons; and the
     * libraries, FFmpeg and the reader's among those in generated, the
     * plugin's aboutlibraries.json, by name.
     */
    fun sections(fonts: List<String>, generated: String): List<Pair<AcknowledgementSection, List<Acknowledgement>>> = listOf(
        AcknowledgementSection.Fonts to fonts(fonts),
        AcknowledgementSection.Icons to listOf(lucide),
        AcknowledgementSection.Libraries to (libraries(generated) + ffmpeg + reader).sortedWith(byName),
    )

    private val byName = compareBy<Acknowledgement, String>(String.CASE_INSENSITIVE_ORDER) { it.name }

    /** The libraries in generated, the plugin's aboutlibraries.json, by name. */
    fun libraries(generated: String): List<Acknowledgement> {
        val recorded = json.decodeFromString<Recorded>(generated).libraries.map {
            val copyright = copyrights[it.uniqueId]
            Acknowledgement(
                copyright?.first ?: it.name ?: it.uniqueId, it.artifactVersion, it.licenses.joinToString(", "),
                listOfNotNull(copyright?.second) + it.licenses.map(::text),
            )
        }
        return (recorded + publicSuffixList).sortedWith(byName)
    }

    /** The fonts whose licenses are in files, the names in [FONTS], named from them. */
    fun fonts(files: List<String>): List<Acknowledgement> = files.mapNotNull { file ->
        val font = file.removeSuffix("-OFL.txt").takeIf { it != file } ?: return@mapNotNull null
        // A reader font by its own name, as the reader's settings show it
        // ("OpenDyslexic"); the rest spaced, "ShishoWordmarkJP" reading
        // "Shisho Wordmark JP".
        val name = BundledFont.entries.firstOrNull { it.displayName.replace(" ", "") == font }?.displayName
            ?: font.replace(Regex("(?<=[a-z])(?=[A-Z])"), " ")
        Acknowledgement(name, null, "OFL-1.1", listOf("$FONTS/$file"))
    }.sortedWith(byName)

    /**
     * text with each paragraph's lines joined, since license files break
     * their lines for 80 columns and a phone wraps them again, leaving every
     * other line short. A line stays apart where its indent differs from the
     * one before (a centered title, a term above its definition), unless the
     * one before ran to the margin, as a paragraph's wrapped lines do
     * whichever of them is indented, or it sits deeper under a list item;
     * after a short heading in capitals; where it starts a list item; and
     * beside a rule of "=" or "-" that underlines a heading. Only spaces
     * change. The iOS app's Acknowledgements.readable does the same.
     */
    fun readable(text: String): String {
        val lines = text.lines()
        val out = StringBuilder()
        lines.forEachIndexed { index, line ->
            val previous = lines.getOrNull(index - 1)
            val joins = previous != null && previous.isNotBlank() && line.isNotBlank() && !rule(previous) && !rule(line) &&
                (indent(previous) == indent(line) || ranToMargin(previous) || (indent(line) > indent(previous) && listItem.containsMatchIn(previous))) &&
                !heading(previous) && !listItem.containsMatchIn(line)
            if (index > 0) out.append(if (joins) " " else "\n")
            out.append(if (joins) line.trim() else line.trimEnd())
        }
        return out.toString()
    }

    // "1.", "1)", "(a)", "a)", "-", "*", or "•" and a space.
    private val listItem = Regex("""^\s*(\d+[.)]|\(?[a-z0-9]{1,3}\)|[-*•])\s""")

    private fun indent(line: String) = line.length - line.trimStart().length

    // A line long enough that the file wrapped it, so the next one goes on
    // with it.
    private fun ranToMargin(line: String) = line.trimEnd().length >= 60

    // Longer lines in capitals are a disclaimer's, wrapped like any other.
    private fun heading(line: String) = line.none(Char::isLowerCase) && line.trim().length <= 30

    private fun rule(line: String) = line.isNotBlank() && line.trim().all { it in "=-_*~" }

    private fun text(spdx: String) = "licenses/$spdx.txt"

    @Serializable
    private class Recorded(val libraries: List<Library>)

    @Serializable
    private class Library(val uniqueId: String, val artifactVersion: String? = null, val name: String? = null, val licenses: List<String> = emptyList())
}
