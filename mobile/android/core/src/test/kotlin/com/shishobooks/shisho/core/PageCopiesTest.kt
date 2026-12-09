package com.shishobooks.shisho.core

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Which downloaded copy of a comic or PDF opens, and when one that won't is removed (#927, as #921 on iOS). */
class PageCopiesTest {
    /** Only a copy that downloading again could fix is removed: never one whose pages the server couldn't list, an older copy, or a locked PDF. */
    @Test
    fun onlyACopyANewDownloadCouldFixIsRemoved() {
        assertTrue(PageCopies.removesCopy(IOException("cut short")))
        assertTrue(PageCopies.removesCopy(ZipArchive.Failure("not a zip")))
        assertFalse(PageCopies.removesCopy(PageCopyFailure.NoPages()))
        assertFalse(PageCopies.removesCopy(PageCopyFailure.NotThisCopy()))
        assertFalse(PageCopies.removesCopy(PageCopyFailure.Locked()))
    }

    @Test
    fun aComicWithNoPagesDoesntOpen() {
        val archive = ZipArchive(ZipBytes.of(zip("1.png")))
        assertFailsWith<PageCopyFailure.NoPages> { PageCopies.pages(archive, emptyList()) }
    }

    /** Even a name or two in common, as a cover kept across a replacement, isn't the same copy. */
    @Test
    fun aComicMissingAListedPageIsntThisCopy() {
        val archive = ZipArchive(ZipBytes.of(zip("cover.png", "1.png")))
        assertFailsWith<PageCopyFailure.NotThisCopy> { PageCopies.pages(archive, listOf("cover.png", "01.png")) }
    }

    @Test
    fun theListedPagesOpenInTheServersOrder() {
        val archive = ZipArchive(ZipBytes.of(zip("b.png", "a.png", "notes.txt")))
        assertEquals(listOf("a.png", "b.png"), PageCopies.pages(archive, listOf("a.png", "b.png")).map { it.name })
    }

    /** A PDF opens again every few pages drawn at a screen's size, thumbnails counting half, which keeps memory flat however far the reader pages. */
    @Test
    fun aPdfOpensAgainEveryFewPages() {
        val reopening = PdfReopening(pagesPerOpening = 8)
        repeat(8) { assertFalse(reopening.drawing(maxPixel = 2000)) }
        assertTrue(reopening.drawing(maxPixel = 2000))
        reopening.reopened()
        // The page that opened it again is the new document's first.
        repeat(7) { assertFalse(reopening.drawing(maxPixel = 2000)) }
        assertTrue(reopening.drawing(maxPixel = 2000))
        reopening.reopened()
        repeat(14) { assertFalse(reopening.drawing(maxPixel = 300)) }
        assertTrue(reopening.drawing(maxPixel = 300))
    }

    private fun zip(vararg names: String): ByteArray {
        val out = ByteArrayOutputStream()
        ZipOutputStream(out).use { zip ->
            for (name in names) {
                zip.putNextEntry(ZipEntry(name))
                zip.write(name.toByteArray())
                zip.closeEntry()
            }
        }
        return out.toByteArray()
    }
}
