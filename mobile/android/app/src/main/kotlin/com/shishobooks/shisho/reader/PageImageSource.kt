package com.shishobooks.shisho.reader

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.ImageDecoder
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import androidx.core.graphics.createBitmap
import com.shishobooks.shisho.core.PageCopies
import com.shishobooks.shisho.core.PageCopyFailure
import com.shishobooks.shisho.core.PageImages
import com.shishobooks.shisho.core.PageSize
import com.shishobooks.shisho.core.PdfReopening
import com.shishobooks.shisho.core.ZipArchive
import com.shishobooks.shisho.core.ZipBytes
import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.nio.ByteBuffer
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * A Page-based File's pages as images, for the image pager (ADR 0025). A
 * page is decoded at the size asked for, off the main thread, and never
 * kept here: [PageBitmaps] keeps what's shown and near it. Safe from any
 * thread.
 */
interface PageImageSource : AutoCloseable {
    val pageCount: Int

    /** Each page's shape, in pixels for a CBZ and points for a PDF, as it's shown (rotation applied). A page that can't be read is portrait. */
    fun pageSizes(): List<PageSize>

    /** The page at most maxPixel on its longer side, or null when it can't be read. Never larger than it is, nor past PageImages.LARGEST_AREA. */
    fun image(page: Int, maxPixel: Int): Bitmap?

    companion object {
        /** Opens a downloaded File's pages: a PDF's drawn on the device, a CBZ's the entries Shisho named. */
        fun open(file: File, fileType: String, pageNames: List<String>): PageImageSource =
            if (fileType == "pdf") PdfPages(file) else CbzPages(file, pageNames)

    }
}

/**
 * A CBZ's pages: the archive entries Shisho named, in Shisho's order (ADR
 * 0025), so a page number is the same page everywhere. The app never sorts
 * or filters them itself.
 */
class CbzPages(file: File, pageNames: List<String>) : PageImageSource {
    private val archive: ZipArchive
    private val entries: List<ZipArchive.Entry>

    init {
        if (pageNames.isEmpty()) throw PageCopyFailure.NoPages()
        val bytes = ZipBytes.of(file)
        archive = try {
            ZipArchive(bytes)
        } catch (error: Exception) {
            bytes.close()
            throw error
        }
        entries = try {
            PageCopies.pages(archive, pageNames)
        } catch (error: PageCopyFailure) {
            archive.close()
            throw error
        }
    }

    override val pageCount: Int get() = entries.size

    override fun pageSizes(): List<PageSize> = entries.map { entry ->
        val prefix = runCatching { archive.prefix(entry, HEADER_BYTES) }.getOrNull()
        prefix?.let(::size)
            // A header further in, as after a large embedded thumbnail.
            ?: runCatching { archive.bytes(entry) }.getOrNull()?.let(::size)
            ?: PageImages.UNKNOWN_SIZE
    }

    // The platform's ExifInterface only misread files before Android 7, older
    // than the app runs on, so it needs no library.
    @SuppressLint("ExifInterface")
    private fun size(bytes: ByteArray): PageSize? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        val normal = android.media.ExifInterface.ORIENTATION_NORMAL
        val orientation = try {
            android.media.ExifInterface(ByteArrayInputStream(bytes)).getAttributeInt(android.media.ExifInterface.TAG_ORIENTATION, normal)
        } catch (_: Exception) {
            normal
        }
        return PageImages.upright(bounds.outWidth, bounds.outHeight, orientation)
    }

    override fun image(page: Int, maxPixel: Int): Bitmap? {
        val entry = entries.getOrNull(page) ?: return null
        val bytes = try {
            archive.bytes(entry)
        } catch (_: IOException) {
            return null
        }
        return try {
            // Downsampled as it's decoded, so the full-size pixels never exist.
            // ImageDecoder turns the page upright from its EXIF and reports
            // the upright size.
            ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(bytes))) { decoder, info, _ ->
                val width = info.size.width
                val height = info.size.height
                val side = PageImages.side(PageSize(width.toDouble(), height.toDouble()), maxPixel)
                val scale = side.toDouble() / max(width, height)
                if (scale < 1) decoder.setTargetSize(max(1, (width * scale).roundToInt()), max(1, (height * scale).roundToInt()))
            }
        } catch (_: Exception) {
            null
        } catch (_: OutOfMemoryError) {
            null
        }
    }

    override fun close() = archive.close()

    private companion object {
        /** The bytes an image's header is read from: most formats put the size in the first few kilobytes. */
        const val HEADER_BYTES = 64 * 1024
    }
}

/**
 * A PDF's pages, each drawn to an image on the device from the downloaded
 * file (ADR 0025), one at a time: PdfRenderer opens one page at once.
 *
 * PDFium keeps what it decoded for a page with the document, so the
 * document is opened afresh every few pages, which lets that go and keeps
 * memory flat however far the reader pages, as the iOS app does.
 */
class PdfPages(file: File) : PageImageSource {
    class Unreadable(cause: Throwable?) : IOException("the PDF couldn't be read", cause)

    private val lock = Any()

    // The copy first opened, which the document opens again from rather than
    // the path, where a replacement downloaded meanwhile may have landed.
    private val copy: ParcelFileDescriptor = try {
        ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
    } catch (error: IOException) {
        throw Unreadable(error)
    }

    private var renderer: PdfRenderer = try {
        openRenderer()
    } catch (error: Exception) {
        copy.close()
        throw error
    }

    private val reopening = PdfReopening()
    private var closed = false

    override val pageCount: Int = renderer.pageCount

    private fun openRenderer(): PdfRenderer {
        val descriptor = try {
            copy.dup()
        } catch (error: IOException) {
            throw Unreadable(error)
        }
        return try {
            PdfRenderer(descriptor)
        } catch (_: SecurityException) {
            descriptor.close()
            throw PageCopyFailure.Locked()
        } catch (error: Exception) {
            descriptor.close()
            throw Unreadable(error)
        }
    }

    override fun pageSizes(): List<PageSize> = synchronized(lock) {
        (0 until pageCount).map { index ->
            try {
                renderer.openPage(index).use { page ->
                    if (page.width > 0 && page.height > 0) PageSize(page.width.toDouble(), page.height.toDouble()) else PageImages.UNKNOWN_SIZE
                }
            } catch (_: Exception) {
                PageImages.UNKNOWN_SIZE
            }
        }
    }

    override fun image(page: Int, maxPixel: Int): Bitmap? = synchronized(lock) {
        if (closed || page !in 0 until pageCount) return null
        if (reopening.drawing(maxPixel)) {
            val fresh = runCatching { openRenderer() }.getOrNull()
            if (fresh != null) {
                renderer.close()
                renderer = fresh
                reopening.reopened()
            }
        }
        try {
            renderer.openPage(page).use { opened ->
                val size = PageSize(max(1, opened.width).toDouble(), max(1, opened.height).toDouble())
                val scale = PageImages.side(size, maxPixel) / max(size.width, size.height)
                val bitmap = createBitmap(max(1, (size.width * scale).roundToInt()), max(1, (size.height * scale).roundToInt()))
                // Paper is white: a page that draws no background shows on it.
                bitmap.eraseColor(Color.WHITE)
                opened.render(bitmap, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                bitmap
            }
        } catch (_: Exception) {
            null
        } catch (_: OutOfMemoryError) {
            null
        }
    }

    override fun close() = synchronized(lock) {
        if (closed) return
        closed = true
        renderer.close()
        copy.close()
    }
}
