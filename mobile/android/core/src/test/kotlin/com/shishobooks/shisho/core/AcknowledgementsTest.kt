package com.shishobooks.shisho.core

import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * The Acknowledgements screen lists what the app ships from the build's own
 * record of it, each with the license texts the app bundles.
 */
class AcknowledgementsTest {
    // As the AboutLibraries plugin writes it, cut down.
    private val generated = """
        {
          "libraries": [
            {"uniqueId": "com.squareup.okhttp3:okhttp", "artifactVersion": "5.5.1", "name": "okhttp", "licenses": ["Apache-2.0"]},
            {"uniqueId": "androidx.activity:activity", "artifactVersion": "1.13.0", "name": "Activity", "website": "https://developer.android.com", "licenses": ["Apache-2.0"]},
            {"uniqueId": "org.example:unnamed", "artifactVersion": "2.0", "licenses": ["Apache-2.0", "MIT"]}
          ],
          "licenses": {"Apache-2.0": {"name": "The Apache License, Version 2.0", "spdxId": "Apache-2.0", "content": ""}}
        }
    """.trimIndent()

    @Test
    fun listsTheLibrariesTheBuildRecordedByNameWithTheirLicenseTexts() {
        val libraries = Acknowledgements.libraries(generated)
        assertEquals(listOf("Activity", "okhttp", "org.example:unnamed", "Public Suffix List"), libraries.map { it.name })
        val activity = libraries.first()
        assertEquals("1.13.0", activity.version)
        assertEquals("Apache-2.0", activity.license)
        assertEquals(listOf("licenses/Apache-2.0.txt"), activity.texts)
        val unnamed = libraries.single { it.name == "org.example:unnamed" }
        assertEquals("Apache-2.0, MIT", unnamed.license)
        assertEquals(listOf("licenses/Apache-2.0.txt", "licenses/MIT.txt"), unnamed.texts)
    }

    @Test
    fun listsOkHttpsPublicSuffixListUnderItsOwnLicense() {
        val list = Acknowledgements.libraries(generated).single { it.name == "Public Suffix List" }
        // Where its source is, as the MPL asks, before the license.
        assertEquals(Acknowledgement("Public Suffix List", null, "MPL-2.0", listOf("licenses/publicsuffix/NOTICE", "licenses/MPL-2.0.txt")), list)
    }

    @Test
    fun showsBrotlisCopyrightBeforeTheMitLicense() {
        val recorded = """{"libraries": [{"uniqueId": "org.brotli:dec", "artifactVersion": "0.1.2", "name": "org.brotli:dec", "licenses": ["MIT"]}]}"""
        val brotli = Acknowledgements.libraries(recorded).single { it.name == "Brotli" }
        // MIT asks for the copyright line, which licenses/MIT.txt, shared by every MIT library, can't hold.
        assertEquals(Acknowledgement("Brotli", "0.1.2", "MIT", listOf("licenses/brotli/NOTICE", "licenses/MIT.txt")), brotli)
    }

    @Test
    fun eachCopyrightNoticeIsInTheAppsAssets() {
        val assets = File("../app/src/main/assets")
        for (path in Acknowledgements.notices) assertTrue(assets.resolve(path).readText().isNotBlank(), path)
    }

    @Test
    fun namesEachFontFromItsLicenseFile() {
        val fonts = Acknowledgements.fonts(listOf("ShishoWordmarkJP-OFL.txt", "Geist-OFL.txt", "GeistMono-OFL.txt", "README.txt"))
        assertEquals(listOf("Geist", "Geist Mono", "Shisho Wordmark JP"), fonts.map { it.name })
        assertEquals(Acknowledgement("Geist Mono", null, "OFL-1.1", listOf("licenses/fonts/GeistMono-OFL.txt")), fonts[1])
    }

    /** A reader font goes by its own name, as the reader's settings and the iOS app show it. */
    @Test
    fun namesAReaderFontAsTheReaderDoes() {
        val fonts = Acknowledgements.fonts(listOf("OpenDyslexic-OFL.txt", "AtkinsonHyperlegible-OFL.txt"))
        assertEquals(listOf("Atkinson Hyperlegible", "OpenDyslexic"), fonts.map { it.name })
    }

    @Test
    fun showsLucidesLicenseWithFeathersForTheIcons() {
        assertEquals(Acknowledgement("Lucide", null, "ISC, MIT", listOf("licenses/lucide/LICENSE")), Acknowledgements.lucide)
    }

    /**
     * The same three sections as the iOS app, in its order, with FFmpeg and
     * the reader's libraries among the rest of the libraries, by name.
     */
    @Test
    fun groupsThemAsTheIosAppDoes() {
        val sections = Acknowledgements.sections(listOf("Geist-OFL.txt"), generated)
        assertEquals(listOf(AcknowledgementSection.Fonts, AcknowledgementSection.Icons, AcknowledgementSection.Libraries), sections.map { it.first })
        assertEquals(listOf("Geist"), sections[0].second.map { it.name })
        assertEquals(listOf(Acknowledgements.lucide), sections[1].second)
        assertEquals(
            listOf("Activity", "fflate", "FFmpeg", "foliate-js", "okhttp", "org.example:unnamed", "Public Suffix List", "zip.js"),
            sections[2].second.map { it.name },
        )
    }

    /** foliate-js and the libraries vendored into it, as the iOS app lists them, each license read where it ships. */
    @Test
    fun showsTheReadersLibrariesWithTheirLicenses() {
        assertEquals(
            listOf(
                Acknowledgement("fflate", null, "MIT", listOf("foliate/vendor/fflate.LICENSE")),
                Acknowledgement("foliate-js", null, "MIT", listOf("foliate/LICENSE")),
                Acknowledgement("zip.js", null, "BSD-3-Clause, BSD-2-Clause", listOf("foliate/vendor/zip.js.LICENSE", "foliate/vendor/zip.js.sjcl.LICENSE")),
            ),
            Acknowledgements.reader,
        )
    }

    @Test
    fun showsFfmpegsNoticeBeforeItsLicense() {
        assertEquals(listOf("licenses/ffmpeg/NOTICE", "licenses/ffmpeg/COPYING.LGPLv2.1"), Acknowledgements.ffmpeg.texts)
    }

    @Test
    fun joinsTheLinesOfAParagraphSoTheScreenWrapsThem() {
        val wrapped = "This app includes FFmpeg, copyright the\nFFmpeg developers, licensed under\nthe LGPL.\n\nOnly its ALAC decoder\nis built."
        assertEquals("This app includes FFmpeg, copyright the FFmpeg developers, licensed under the LGPL.\n\nOnly its ALAC decoder is built.", Acknowledgements.readable(wrapped))
    }

    @Test
    fun joinsIndentedLinesKeepingTheirIndent() {
        val apache = "      \"License\" shall mean the terms\n      and conditions for use."
        assertEquals("      \"License\" shall mean the terms and conditions for use.", Acknowledgements.readable(apache))
    }

    @Test
    fun joinsAListItemsHangingIndent() {
        val bsd = "1. Redistributions of source code must retain the above copyright notice, this\n   list of conditions."
        assertEquals("1. Redistributions of source code must retain the above copyright notice, this list of conditions.", Acknowledgements.readable(bsd))
    }

    @Test
    fun startsAListItemBeforeACombiningMark() {
        assertEquals("words\n1. \u0301second", Acknowledgements.readable("words\n1. \u0301second"))
    }

    @Test
    fun joinsADeeperLineAfterOneThatRanToTheMargin() {
        val note = "[This is the first released version of the Lesser GPL.  It also counts\n as the successor of the GNU Library Public License, version 2, hence\n the version number 2.1.]"
        assertEquals(
            "[This is the first released version of the Lesser GPL.  It also counts as the successor of the GNU Library Public License, version 2, hence the version number 2.1.]",
            Acknowledgements.readable(note),
        )
    }

    @Test
    fun joinsAParagraphWhoseFirstLineIsIndented() {
        val gnu = "  The licenses for most software are designed to take away your\nfreedom to share and change it."
        assertEquals("  The licenses for most software are designed to take away your freedom to share and change it.", Acknowledgements.readable(gnu))
    }

    // Lines end only at "\n", "\r\n", or "\r", on both platforms, so a page
    // break in a GNU license stays as it is.
    @Test
    fun keepsAFormFeedWithinItsLine() {
        assertEquals("one\u000Ctwo", Acknowledgements.readable("one\u000Ctwo"))
    }

    @Test
    fun joinsAParagraphInCapitals() {
        val disclaimer = "THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND,\nEXPRESS OR IMPLIED."
        assertEquals("THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED.", Acknowledgements.readable(disclaimer))
    }

    @Test
    fun keepsLinesSetApartByIndentHeadingsAndLists() {
        val kept = listOf(
            "                                 Apache License\n                           Version 2.0, January 2004",
            "PREAMBLE\nThe goals of the Open Font License",
            "Permission is granted, subject to the following conditions:\n1) Neither the Font Software nor any\n2) Original or Modified Versions",
            "   (a) You must give\n   (b) You must cause",
            "Some text\n- an item\n* another",
            "Mozilla Public License Version 2.0\n==================================",
            "1. Definitions\n--------------",
            "                  GNU LESSER GENERAL PUBLIC LICENSE\n                       Version 2.1, February 1999",
            "1.1. \"Contributor\"\n    means each individual or legal entity",
        )
        for (text in kept) assertEquals(text, Acknowledgements.readable(text))
    }
}
