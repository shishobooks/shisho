package com.shishobooks.shisho.core

import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.extension.AfterEachCallback
import org.junit.jupiter.api.extension.ExtensionContext
import java.io.File
import java.nio.file.Files

/**
 * The temp folders a test makes, deleted when it ends, along with what it
 * opened in them, closed first so a SQLite database's -wal and -shm files go
 * too. JUnit runs it after every test in this module:
 * junit-platform.properties turns on finding extensions, and
 * META-INF/services names this one. The test task fails a run that leaves
 * anything in its temp folder.
 */
class TempFiles : AfterEachCallback {
    override fun afterEach(context: ExtensionContext) {
        val (closing, made) = synchronized(Companion) {
            (closers.toList() to folders.toList()).also {
                closers.clear()
                folders.clear()
            }
        }
        try {
            runBlocking { withTimeout(CLOSE_TIMEOUT) { closing.asReversed().forEach { it() } } }
        } finally {
            val left = made.filterNot { it.deleteRecursively() }
            check(left.isEmpty()) { "Couldn't delete $left" }
        }
    }

    companion object {
        private const val CLOSE_TIMEOUT = 10_000L
        private val closers = mutableListOf<suspend () -> Unit>()
        private val folders = mutableListOf<File>()

        /** A new empty folder, deleted when the test ends. */
        fun folder(prefix: String): File =
            Files.createTempDirectory(prefix).toFile().also { synchronized(Companion) { folders += it } }

        /** Runs close when the test ends, before its folders are deleted. */
        fun <T> closing(value: T, close: suspend (T) -> Unit): T =
            value.also { synchronized(Companion) { closers += { close(it) } } }

        /** A catalog in a new folder, closed and deleted when the test ends. */
        fun store(path: String = folder("catalog").resolve("catalog.sqlite").path): CatalogStore =
            closing(CatalogStore(path)) { it.close() }
    }
}
