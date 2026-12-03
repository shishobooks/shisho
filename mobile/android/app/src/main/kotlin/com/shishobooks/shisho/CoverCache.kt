package com.shishobooks.shisho

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.CoverKey
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** An account's covers, decoded and ready to draw. */
class CoverCache(val files: CoverFiles) {
    /** Recently shown covers: decoded, a cover takes 4 bytes a pixel whatever its file's size. */
    private val memory = object : LruCache<String, ImageBitmap>(64 * 1024 * 1024) {
        override fun sizeOf(key: String, value: ImageBitmap) = value.width * value.height * 4
    }

    /** The cover if it's in memory: what a screen can show at once. */
    fun inMemory(key: CoverKey, size: Int): ImageBitmap? = memory[files.name(key, size)]

    /**
     * The cover, from memory, disk, or the server, or null when there's none
     * or the server can't be reached.
     */
    suspend fun image(key: CoverKey, size: Int): ImageBitmap? {
        inMemory(key, size)?.let { return it }
        val bytes = files.bytes(key, size) ?: return null
        val image = withContext(Dispatchers.Default) {
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inPreferredConfig = Bitmap.Config.ARGB_8888 })?.asImageBitmap()
        }
        if (image == null) {
            files.forget(key, size)
            return null
        }
        image.prepareToDraw()
        // One of another size, standing in offline, gives way once the server
        // is back.
        if (files.isKept(key, size)) memory.put(files.name(key, size), image)
        return image
    }
}
