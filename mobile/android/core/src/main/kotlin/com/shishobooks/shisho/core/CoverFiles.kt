package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import kotlin.coroutines.coroutineContext

/**
 * An account's covers, kept on disk as they're first seen so they show
 * offline. Each is keyed by its Book's cover version, so an edited cover is a
 * new file, and each Book's covers have a folder of their own, so replacing
 * one never lists every cover.
 */
class CoverFiles(private val folder: File, private val renderKey: String, private val fetch: suspend (CoverOwner, version: String, size: Int) -> ByteArray) {
    constructor(client: ApiClient, folder: File, renderKey: String) : this(folder, renderKey, { owner, version, size ->
        when (owner) {
            is CoverOwner.Book -> client.cover(owner.id, version, size, renderKey)
            is CoverOwner.File -> client.fileCover(owner.id, version, size, renderKey)
        }
    })

    /** Unique across owners, so a memory cache can hold every one's by it. */
    fun name(key: CoverKey, size: Int): String = "${key.owner.folderName}-${key.version}-$size-r$renderKey"

    /**
     * The cover from disk or the server, or null when there's none or the
     * server can't be reached.
     */
    suspend fun bytes(key: CoverKey, size: Int): ByteArray? = withContext(Dispatchers.IO) {
        if (key.version.isEmpty()) return@withContext null
        val file = file(key, size)
        read(file) ?: try {
            val fetched = fetch(key.owner, key.version, size)
            // A view that moved on to a newer version canceled this download;
            // its answer must not prune the newer version from disk.
            coroutineContext.ensureActive()
            removeOlderVersions(key)
            write(file, fetched)
            fetched
        } catch (error: CancellationException) {
            throw error
        } catch (_: ApiError) {
            otherSize(key)
        }
    }

    /**
     * Whether the cover is on the device at this size and version, found
     * without reading it, so downloading every cover passes over those
     * already here cheaply.
     */
    fun isKept(key: CoverKey, size: Int): Boolean = key.version.isNotEmpty() && file(key, size).exists()

    /** Forgets a kept cover that couldn't be shown, to fetch it again. */
    fun forget(key: CoverKey, size: Int) {
        file(key, size).delete()
    }

    private fun file(key: CoverKey, size: Int) = File(folder(key.owner), name(key, size) + ".jpg")

    private fun folder(owner: CoverOwner) = File(folder, owner.folderName)

    private val CoverOwner.folderName: String
        get() = when (this) {
            is CoverOwner.Book -> id.toString()
            is CoverOwner.File -> "file-$id"
        }

    private fun read(file: File): ByteArray? = try {
        file.readBytes()
    } catch (_: IOException) {
        null
    }

    private fun write(file: File, bytes: ByteArray) {
        try {
            file.parentFile?.mkdirs()
            // Named as this version's, so another of its sizes, fetched at
            // the same time, doesn't prune it with the older versions.
            val next = Files.createTempFile(file.parentFile?.toPath(), file.nameWithoutExtension, ".part")
            Files.write(next, bytes)
            Files.move(next, file.toPath(), StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE)
        } catch (_: IOException) {
            // The disk is full: the cover shows now, and is fetched again.
        }
    }

    /**
     * The largest size kept of this version of the cover, for when the size
     * asked for can't be fetched: a Book seen in the grid offline still has
     * its cover on its own page.
     */
    private fun otherSize(key: CoverKey): ByteArray? {
        val prefix = "${key.owner.folderName}-${key.version}-"
        return folder(key.owner).list().orEmpty()
            .filter { it.startsWith(prefix) && it.endsWith("-r$renderKey.jpg") }
            .maxByOrNull { it.removePrefix(prefix).substringBefore('-').toIntOrNull() ?: 0 }
            ?.let { read(File(folder(key.owner), it)) }
    }

    /**
     * Deletes the owner's covers of other versions: an edited cover replaces
     * them.
     */
    private fun removeOlderVersions(key: CoverKey) {
        val current = "${key.owner.folderName}-${key.version}-"
        folder(key.owner).list().orEmpty().filter { !it.startsWith(current) }.forEach { File(folder(key.owner), it).delete() }
    }

    companion object {
        private val sizes = listOf(128, 256, 512, 1024)

        /**
         * The cover thumbnail size for a view this many pixels wide, from the
         * sizes the server makes.
         */
        fun sizeFor(pixels: Int): Int = sizes.firstOrNull { it >= pixels } ?: sizes.last()

        /** The size a File's own cover is downloaded ahead at. */
        const val FILE_SIZE = 512

        /**
         * The size an owner's cover is downloaded ahead of being seen at: a
         * Book's at the grid's, given here, since it depends on the screen.
         */
        fun sizeAhead(owner: CoverOwner, gridSize: Int): Int = if (owner is CoverOwner.File) FILE_SIZE else gridSize
    }
}
