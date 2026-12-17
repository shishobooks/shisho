package com.shishobooks.shisho.core

import androidx.sqlite.SQLiteConnection
import androidx.sqlite.SQLiteStatement
import androidx.sqlite.driver.bundled.BundledSQLiteDriver
import androidx.sqlite.execSQL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File
import java.util.concurrent.ConcurrentHashMap

/** One step of a database's schema, run once, in order, and never edited once released. */
class Migration(val name: String, val apply: (Db) -> Unit)

/**
 * A SQLite file with one writer and a pool of readers beside it (WAL), whose
 * reads a screen can observe: [observe] runs a read again whenever a write
 * changes a table it read.
 *
 * Every statement goes through [Db], which knows each one's tables from its
 * SQL, so nothing has to say what it reads or changes.
 */
class Database(private val path: String, private val migrations: List<Migration>, eraseOnSchemaChange: Boolean = false) {
    private val driver = BundledSQLiteDriver().apply { addExtension(UintCollation.library, UintCollation.ENTRY_POINT) }
    private val writing = Mutex()
    private val writer: Db

    /**
     * The readers free to use. A read canceled just as it's handed one never
     * gets it, so it goes back.
     */
    private val readers: Channel<Db> = Channel(Channel.UNLIMITED) { returnReader(it) }

    /** Goes up with each write; which write last changed each table, by its number. */
    private val version = MutableStateFlow(0L)
    private val changedAt = ConcurrentHashMap<String, Long>()

    init {
        File(path).parentFile?.mkdirs()
        if (eraseOnSchemaChange && schemaChanged()) erase()
        writer = open()
        migrate(writer)
        val tables = Tables(writer)
        writer.tables = tables
        repeat(READERS) {
            readers.trySend(open().apply {
                this.tables = tables
                run("PRAGMA query_only = ON")
            })
        }
    }

    /** Runs block in one transaction on the writer. */
    suspend fun <T> write(block: (Db) -> T): T = withContext(Dispatchers.IO) {
        writing.withLock {
            val result = writer.transaction("BEGIN IMMEDIATE", block)
            val changed = writer.takeChanged()
            if (changed.isNotEmpty()) {
                val next = version.value + 1
                for (table in changed) changedAt[table] = next
                version.update { next }
            }
            result
        }
    }

    /** Runs block on a reader, which sees one moment of the database throughout. */
    suspend fun <T> read(block: (Db) -> T): T = withContext(Dispatchers.IO) {
        val db = readers.receive()
        try {
            db.transaction("BEGIN", block)
        } finally {
            returnReader(db)
        }
    }

    private fun returnReader(db: Db) {
        readers.trySend(db)
    }

    /**
     * What block reads, now and again whenever a write changes a table it
     * read, leaving out results that come out the same, which comparing two
     * long lists to tell is too slow for the main thread.
     */
    fun <T> observe(block: (Db) -> T): Flow<T> = flow {
        while (true) {
            // Before the read, so a write that lands during it counts as new.
            val seen = version.value
            val (result, tables) = read { db ->
                db.recordReads()
                block(db) to db.takeReads()
            }
            emit(result)
            version.first { tables.any { table -> (changedAt[table] ?: 0) > seen } }
        }
    }.distinctUntilChanged().flowOn(Dispatchers.Default)

    /** Closes every connection; the database can't be used after. */
    suspend fun close() = withContext(Dispatchers.IO) {
        writing.withLock { writer.close() }
        repeat(READERS) { readers.receive().close() }
    }

    private fun open(): Db {
        val connection = driver.open(path)
        connection.execSQL("PRAGMA journal_mode = WAL")
        connection.execSQL("PRAGMA synchronous = NORMAL")
        connection.execSQL("PRAGMA foreign_keys = ON")
        connection.execSQL("PRAGMA busy_timeout = 5000")
        return Db(connection)
    }

    private fun migrate(db: Db) {
        val done = db.first("PRAGMA user_version") { it.int(0) } ?: 0
        check(done <= migrations.size) { "The database is from a newer version of the app" }
        migrations.drop(done).forEachIndexed { index, migration ->
            db.transaction("BEGIN IMMEDIATE") {
                migration.apply(it)
                it.run("PRAGMA user_version = ${done + index + 1}")
            }
        }
    }

    /**
     * Whether a migration this file already ran was edited since, as one is
     * before its first release: the schema it would make now differs.
     */
    private fun schemaChanged(): Boolean {
        if (!File(path).exists()) return false
        val existing = Db(driver.open(path))
        val made = Db(driver.open(":memory:"))
        try {
            val done = existing.first("PRAGMA user_version") { it.int(0) } ?: 0
            if (done > migrations.size) return true
            for (migration in migrations.take(done)) migration.apply(made)
            return schema(existing) != schema(made)
        } finally {
            existing.close()
            made.close()
        }
    }

    private fun schema(db: Db): List<String> =
        db.query("SELECT type || name || COALESCE(sql, '') FROM sqlite_master ORDER BY 1") { it.string(0) }

    private fun erase() {
        for (suffix in listOf("", "-wal", "-shm")) File(path + suffix).delete()
    }

    private companion object {
        const val READERS = 3
    }
}

/** The database's tables, and which each one's deletes reach by a cascade. */
internal class Tables(db: Db) {
    private val all: Set<String> = db.query("SELECT name FROM sqlite_master WHERE type = 'table'") { it.string(0) }.toSet()
    private val cascades: Map<String, Set<String>>
    private val read = ConcurrentHashMap<String, Set<String>>()

    init {
        val direct = mutableMapOf<String, MutableSet<String>>()
        for (table in all) {
            for (parent in db.query("SELECT \"table\" FROM pragma_foreign_key_list('$table') WHERE on_delete = 'CASCADE'") { it.string(0) }) {
                direct.getOrPut(parent) { mutableSetOf() } += table
            }
        }
        cascades = all.associateWith { table ->
            generateSequence(setOf(table)) { level -> level.flatMap { direct[it].orEmpty() }.toSet().takeIf { it.isNotEmpty() } }
                .take(all.size).flatten().toSet()
        }
    }

    /** The tables a statement reads. */
    fun readBy(sql: String): Set<String> =
        // Only SQL written out once is worth keeping; ids written into it make each one new.
        if (sql.length > 4000) names(sql) else read.getOrPut(sql) { names(sql) }

    /** The tables a statement changes, or none when it changes nothing. */
    fun changedBy(sql: String): Set<String> {
        val match = CHANGE.find(sql) ?: return emptySet()
        val table = match.groupValues[2]
        // A row replaced or deleted takes the rows under it.
        return if (match.groupValues[1].uppercase().let { it.startsWith("DELETE") || it.contains("REPLACE") }) cascades[table] ?: setOf(table) else setOf(table)
    }

    private fun names(sql: String): Set<String> = WORD.findAll(sql).map { it.value }.filter { it in all }.toSet()

    private companion object {
        val WORD = Regex("[a-z_]+")
        val CHANGE = Regex("^\\s*(INSERT(?:\\s+OR\\s+\\w+)?\\s+INTO|REPLACE\\s+INTO|UPDATE|DELETE\\s+FROM)\\s+(\\w+)", RegexOption.IGNORE_CASE)
    }
}

/** One connection, used by one thread at a time. */
class Db internal constructor(private val connection: SQLiteConnection) {
    internal var tables: Tables? = null
    private val changed = mutableSetOf<String>()
    private var reads: MutableSet<String>? = null

    /** Statements kept prepared, the least recently used dropped. */
    private val statements = object : LinkedHashMap<String, SQLiteStatement>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, SQLiteStatement>): Boolean {
            val drop = size > 64
            if (drop) eldest.value.close()
            return drop
        }
    }

    /** Runs a statement that returns nothing. */
    fun execute(sql: String, vararg arguments: Any?) {
        tables?.changedBy(sql)?.let { changed += it }
        prepared(sql, arguments) { it.step() }
    }

    /** Every row of a query, read by [read]. */
    fun <T> query(sql: String, vararg arguments: Any?, read: (Row) -> T): List<T> {
        reads?.let { seen -> tables?.readBy(sql)?.let { seen += it } }
        return prepared(sql, arguments) { statement ->
            val row = Row(statement)
            buildList { while (statement.step()) add(read(row)) }
        }
    }

    /** The first row of a query, or null without one. */
    fun <T> first(sql: String, vararg arguments: Any?, read: (Row) -> T): T? {
        reads?.let { seen -> tables?.readBy(sql)?.let { seen += it } }
        return prepared(sql, arguments) { statement -> if (statement.step()) read(Row(statement)) else null }
    }

    /** The first column of every row, as ids. */
    fun longs(sql: String, vararg arguments: Any?): List<Long> = query(sql, *arguments) { it.long(0) }

    internal fun run(sql: String) = connection.execSQL(sql)

    internal fun <T> transaction(begin: String, block: (Db) -> T): T {
        run(begin)
        try {
            val result = block(this)
            run("COMMIT")
            return result
        } catch (error: Throwable) {
            changed.clear()
            reads = null
            // SQLite may have rolled back already, as on a full disk, and then
            // refuses to, which mustn't hide why.
            try {
                run("ROLLBACK")
            } catch (rollback: Exception) {
                error.addSuppressed(rollback)
            }
            throw error
        }
    }

    internal fun takeChanged(): Set<String> = changed.toSet().also { changed.clear() }

    internal fun recordReads() {
        reads = mutableSetOf()
    }

    internal fun takeReads(): Set<String> = reads.orEmpty().toSet().also { reads = null }

    internal fun close() {
        for (statement in statements.values) statement.close()
        statements.clear()
        connection.close()
    }

    private fun <T> prepared(sql: String, arguments: Array<out Any?>, use: (SQLiteStatement) -> T): T {
        // Taken out while in use, so a read that runs the same SQL inside
        // another gets its own.
        val statement = statements.remove(sql) ?: connection.prepare(sql)
        var keep = false
        try {
            arguments.forEachIndexed { index, value -> bind(statement, index + 1, value) }
            val result = use(statement)
            keep = true
            return result
        } finally {
            if (keep) {
                statement.reset()
                statement.clearBindings()
                statements.put(sql, statement)?.close()
            } else {
                statement.close()
            }
        }
    }

    private fun bind(statement: SQLiteStatement, index: Int, value: Any?) {
        when (value) {
            null -> statement.bindNull(index)
            is Boolean -> statement.bindLong(index, if (value) 1 else 0)
            is Int -> statement.bindLong(index, value.toLong())
            is Long -> statement.bindLong(index, value)
            is Double -> statement.bindDouble(index, value)
            is String -> statement.bindText(index, value)
            else -> error("can't bind ${value::class}")
        }
    }
}

/** The row a query is at, read by column name or place. */
class Row internal constructor(private val statement: SQLiteStatement) {
    private val places: Map<String, Int> by lazy(LazyThreadSafetyMode.NONE) {
        (0 until statement.getColumnCount()).associateBy { statement.getColumnName(it) }
    }

    private fun at(name: String): Int = places[name] ?: error("no column $name")

    fun long(index: Int): Long = statement.getLong(index)
    fun int(index: Int): Int = statement.getLong(index).toInt()
    fun string(index: Int): String = statement.getText(index)
    fun stringOrNull(index: Int): String? = if (statement.isNull(index)) null else statement.getText(index)
    fun double(index: Int): Double = statement.getDouble(index)
    fun longOrNull(index: Int): Long? = if (statement.isNull(index)) null else statement.getLong(index)
    fun doubleOrNull(index: Int): Double? = if (statement.isNull(index)) null else statement.getDouble(index)

    fun long(name: String): Long = statement.getLong(at(name))
    fun int(name: String): Int = long(name).toInt()
    fun boolean(name: String): Boolean = long(name) != 0L
    fun string(name: String): String = statement.getText(at(name))
    fun double(name: String): Double = statement.getDouble(at(name))

    fun longOrNull(name: String): Long? = at(name).let { if (statement.isNull(it)) null else statement.getLong(it) }
    fun intOrNull(name: String): Int? = longOrNull(name)?.toInt()
    fun booleanOrNull(name: String): Boolean? = longOrNull(name)?.let { it != 0L }
    fun stringOrNull(name: String): String? = at(name).let { if (statement.isNull(it)) null else statement.getText(it) }
    fun doubleOrNull(name: String): Double? = at(name).let { if (statement.isNull(it)) null else statement.getDouble(it) }
}
