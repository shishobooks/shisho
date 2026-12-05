package com.shishobooks.shisho.reader

import android.graphics.fonts.Font
import com.shishobooks.shisho.core.ImportedFontStore
import java.io.File
import java.io.IOException

/**
 * Whether an imported font reads as one, as iOS checks by loading it: a
 * file cut short starts like a font too. Android can't load WOFF2, which
 * only the page's WebView reads, so that one's header must at least agree
 * with the file.
 */
fun readsAsFont(file: File): Boolean {
    if (!ImportedFontStore.looksLikeFont(file)) return false
    val head = head(file, WOFF2_HEADER) ?: return false
    if (head.copyOfRange(0, 4).toString(Charsets.ISO_8859_1) == "wOF2") return woff2Fits(head, file.length())
    return try {
        Font.Builder(file).build()
        true
    } catch (_: IOException) {
        false
    } catch (_: RuntimeException) {
        // Android's parser reads past the end of a file cut short.
        false
    }
}

/** A WOFF2 header's length is the whole file's, and it has tables. */
private fun woff2Fits(head: ByteArray, size: Long): Boolean {
    if (head.size < WOFF2_HEADER) return false
    val length = (0 until 4).fold(0L) { total, i -> (total shl 8) or (head[8 + i].toLong() and 0xFF) }
    val tables = ((head[12].toInt() and 0xFF) shl 8) or (head[13].toInt() and 0xFF)
    return length == size && tables > 0
}

/** Up to count bytes from the start of file, or null when it can't be read. */
private fun head(file: File, count: Int): ByteArray? = try {
    file.inputStream().use { input ->
        val bytes = ByteArray(count)
        var read = 0
        while (read < count) {
            val n = input.read(bytes, read, count - read)
            if (n < 0) break
            read += n
        }
        bytes.copyOf(read)
    }
} catch (_: IOException) {
    null
}

/** A WOFF2 file's header, before its table directory. */
private const val WOFF2_HEADER = 48
