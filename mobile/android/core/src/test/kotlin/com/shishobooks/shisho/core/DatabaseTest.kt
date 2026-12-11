package com.shishobooks.shisho.core

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class DatabaseTest {
    private val path = TempFiles.folder("db").resolve("test.sqlite").path
    private val v1 = Migration("v1") { db ->
        db.run("CREATE TABLE parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)")
        db.run("CREATE TABLE children (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL REFERENCES parents (id) ON DELETE CASCADE)")
        db.run("CREATE TABLE others (id INTEGER PRIMARY KEY)")
    }

    /** The databases a test leaves open, closed when it ends, before TempFiles deletes their folder. */
    private val opened = mutableListOf<Database>()

    private fun open(migrations: List<Migration>, eraseOnSchemaChange: Boolean = false) =
        Database(path, migrations, eraseOnSchemaChange).also { opened += it }

    private suspend fun Database.shut() {
        opened -= this
        close()
    }

    @AfterTest
    fun closeTheRest() = runBlocking { opened.forEach { it.close() } }

    @Test
    fun aScreenSeesEachChangeToWhatItReads() = runBlocking {
        val database = open(listOf(v1))
        val seen = Channel<Long>(Channel.UNLIMITED)
        val job = launch(Dispatchers.Default) {
            database.observe { db -> db.first("SELECT COUNT(*) FROM children") { it.long(0) } }.collect { seen.send(it!!) }
        }
        assertEquals(0, withTimeout(5000) { seen.receive() })
        database.write { db ->
            db.execute("INSERT INTO parents (id, name) VALUES (1, 'a')")
            db.execute("INSERT INTO children (id, parent_id) VALUES (1, 1), (2, 1)")
        }
        assertEquals(2, withTimeout(5000) { seen.receive() })

        // Another table's change says nothing, and neither does one that
        // leaves what it reads the same.
        database.write { db -> db.execute("INSERT INTO others (id) VALUES (1)") }
        database.write { db -> db.execute("UPDATE children SET parent_id = 1") }
        assertNull(withTimeoutOrNull(200) { seen.receive() })

        // A cascade counts as a change to the table it reaches.
        database.write { db -> db.execute("DELETE FROM parents WHERE id = 1") }
        assertEquals(0, withTimeout(5000) { seen.receive() })
        job.cancel()
    }

    @Test
    fun aReaderSeesOneMomentThroughout() = runBlocking {
        val database = open(listOf(v1))
        val started = CompletableDeferred<Unit>()
        val written = CompletableDeferred<Unit>()
        val counts = launch(Dispatchers.Default) {
            val (before, after) = database.read { db ->
                val before = db.longs("SELECT id FROM others")
                started.complete(Unit)
                runBlocking { written.await() }
                before to db.longs("SELECT id FROM others")
            }
            assertEquals(before, after)
        }
        started.await()
        database.write { db -> db.execute("INSERT INTO others (id) VALUES (7)") }
        written.complete(Unit)
        counts.join()
        assertEquals(listOf(7L), database.read { db -> db.longs("SELECT id FROM others") })
    }

    @Test
    fun aFailedWriteChangesNothing() = runBlocking {
        val database = open(listOf(v1))
        assertFailsWith<IllegalStateException> {
            database.write { db ->
                db.execute("INSERT INTO others (id) VALUES (1)")
                error("stop")
            }
        }
        assertEquals(emptyList(), database.read { db -> db.longs("SELECT id FROM others") })
        database.write { db -> db.execute("INSERT INTO others (id) VALUES (2)") }
        assertEquals(listOf(2L), database.read { db -> db.longs("SELECT id FROM others") })
    }

    @Test
    fun migrationsRunOnceAndInOrder() = runBlocking {
        open(listOf(v1)).apply { write { db -> db.execute("INSERT INTO others (id) VALUES (1)") } }.shut()
        val v2 = Migration("v2") { db -> db.run("ALTER TABLE others ADD COLUMN note TEXT NOT NULL DEFAULT 'kept'") }
        val updated = open(listOf(v1, v2))
        assertEquals(listOf("kept"), updated.read { db -> db.query("SELECT note FROM others") { it.string("note") } })
        updated.shut()
        assertEquals(listOf("kept"), open(listOf(v1, v2)).read { db -> db.query("SELECT note FROM others") { it.string("note") } })
    }

    /** A debug build whose unreleased migration was edited starts again; any other keeps what it has. */
    @Test
    fun anEditedMigrationStartsAgainInDebugBuilds() = runBlocking {
        open(listOf(v1)).apply { write { db -> db.execute("INSERT INTO others (id) VALUES (1)") } }.shut()
        open(listOf(v1), eraseOnSchemaChange = true).apply {
            assertEquals(listOf(1L), read { db -> db.longs("SELECT id FROM others") }, "unchanged")
            shut()
        }
        val edited = Migration("v1") { db ->
            v1.apply(db)
            db.run("CREATE TABLE more (id INTEGER PRIMARY KEY)")
        }
        val erased = open(listOf(edited), eraseOnSchemaChange = true)
        assertEquals(emptyList(), erased.read { db -> db.longs("SELECT id FROM others") })
        assertEquals(emptyList(), erased.read { db -> db.longs("SELECT id FROM more") })
    }

    @Test
    fun manyReadsAndWritesAtOnce() = runBlocking {
        val database = open(listOf(v1))
        withContext(Dispatchers.Default) {
            repeat(50) { n ->
                launch { database.write { db -> db.execute("INSERT INTO others (id) VALUES (?)", n.toLong()) } }
                launch { database.read { db -> db.longs("SELECT id FROM others") } }
            }
        }
        assertEquals(50, database.read { db -> db.longs("SELECT id FROM others") }.size)
    }

    /** A screen going away while its read waits for a connection leaves the connection for others. */
    @Test
    fun canceledReadsKeepEveryConnection() = runBlocking {
        val database = open(listOf(v1))
        repeat(200) {
            val reads = List(12) { launch(Dispatchers.Default) { database.read { db -> db.longs("SELECT 1") } } }
            reads.forEach { it.cancel() }
            reads.forEach { it.join() }
        }
        withTimeout(5000) { repeat(5) { database.read { db -> db.longs("SELECT 1") } } }
        Unit
    }

    /** SQLite can roll back by itself, as on a full disk, and then refuses to. */
    @Test
    fun aFailedRollbackDoesntHideWhatFailed() = runBlocking {
        val database = open(listOf(v1))
        val error = assertFailsWith<IllegalStateException> {
            database.write { db ->
                db.run("ROLLBACK")
                error("the disk is full")
            }
        }
        assertEquals("the disk is full", error.message)
        database.write { db -> db.execute("INSERT INTO others (id) VALUES (1)") }
        assertEquals(listOf(1L), database.read { db -> db.longs("SELECT id FROM others") })
    }
}
