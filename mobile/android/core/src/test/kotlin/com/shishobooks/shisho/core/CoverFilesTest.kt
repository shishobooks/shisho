package com.shishobooks.shisho.core

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import java.io.File
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CoverFilesTest {
    private val folder: File = TempFiles.folder("covers")
    private val fetched = mutableListOf<String>()
    private var offline = false
    private val covers = CoverFiles(folder, renderKey = "1") { owner, version, size ->
        if (offline) throw ApiError.Unreachable("offline")
        synchronized(fetched) { fetched += "$owner $version $size" }
        "$version $size".encodeToByteArray()
    }

    private fun key(version: String, owner: CoverOwner = CoverOwner.Book(7)) = CoverKey(owner, version)

    @Test
    fun aCoverIsFetchedOnceThenKept() = runTest {
        assertContentEquals("v1 256".encodeToByteArray(), covers.bytes(key("v1"), 256))
        offline = true
        assertContentEquals("v1 256".encodeToByteArray(), covers.bytes(key("v1"), 256))
        assertEquals(1, fetched.size)
    }

    /**
     * Offline, a cover kept at another size stands in for the one asked for.
     * Another version of the cover never does: it was replaced.
     */
    @Test
    fun anotherSizeStandsInOffline() = runTest {
        covers.bytes(key("v1"), 128)
        covers.bytes(key("v1"), 512)
        offline = true
        assertContentEquals("v1 512".encodeToByteArray(), covers.bytes(key("v1"), 1024))
        assertNull(covers.bytes(key("v2"), 1024))
    }

    @Test
    fun anEditedCoverReplacesTheOnesBefore() = runTest {
        covers.bytes(key("v1"), 128)
        covers.bytes(key("v1"), 512)
        covers.bytes(key("v2"), 128)
        assertEquals(listOf("7-v2-128-r1.jpg"), File(folder, "7").list().orEmpty().toList())
    }

    /** Two sizes of an edited cover arriving at once, as for a row and to keep with a Download, are both kept. */
    @Test
    fun sizesFetchedAtOnceAreBothKept() = runTest {
        repeat(500) { edit ->
            coroutineScope { for (size in listOf(128, 512)) launch(Dispatchers.IO) { covers.bytes(key("v$edit"), size) } }
            assertTrue(covers.isKept(key("v$edit"), 128) && covers.isKept(key("v$edit"), 512), "edit $edit")
        }
    }

    /** A Book and a File with the same id keep their covers apart. */
    @Test
    fun aFilesCoverIsItsOwn() = runTest {
        covers.bytes(key("v1"), 128)
        covers.bytes(key("v1", CoverOwner.File(7)), 128)
        assertEquals(2, fetched.size)
    }

    @Test
    fun knowsACoverIsKeptWithoutReadingIt() = runTest {
        covers.bytes(key("v1"), 512)
        assertTrue(covers.isKept(key("v1"), 512))
        assertFalse(covers.isKept(key("v1"), 1024))
        assertFalse(covers.isKept(key("v2"), 512))
        assertFalse(covers.isKept(key("v1", CoverOwner.Book(8)), 512))
    }

    /** A view that moved on to a newer version leaves what it has kept. */
    @Test
    fun aCanceledDownloadPrunesNothing() = runTest {
        covers.bytes(key("v2"), 128)
        val started = CompletableDeferred<Unit>()
        val slow = CoverFiles(folder, renderKey = "1") { _, _, _ ->
            started.complete(Unit)
            CompletableDeferred<ByteArray>().await()
        }
        val download = async { slow.bytes(key("v1"), 128) }
        started.await()
        download.cancelAndJoin()
        assertTrue(covers.isKept(key("v2"), 128))
    }

    @Test
    fun theSizeIsTheSmallestTheServerMakesThatFits() {
        assertEquals(listOf(128, 256, 512, 1024, 1024), listOf(100, 256, 257, 1000, 2000).map(CoverFiles::sizeFor))
    }
}
