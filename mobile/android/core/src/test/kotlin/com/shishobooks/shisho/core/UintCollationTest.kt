package com.shishobooks.shisho.core

import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The uint collation every database opens with: SQLite's uint.c, which the
 * app builds for each ABI and these tests build for the host. The same cases
 * as the server's `TestCompareUint` (pkg/sqliteconn) and iOS's
 * `UintCollationTests`.
 */
class UintCollationTest {
    private val cases = listOf(
        Triple("Naruto v2", "Naruto v10", -1),
        Triple("Naruto v10", "Naruto v2", 1),
        Triple("Naruto v1", "Naruto v001", 0),
        Triple("Naruto v001", "Naruto v2", -1),
        Triple("Naruto v1.5", "Naruto v2", -1),
        Triple("Naruto v1.5", "Naruto v1.10", -1),
        Triple("Naruto v9", "Naruto v9 Extra", -1),
        Triple("Naruto", "Naruto v1", -1),
        Triple("x00123y", "x123y", 0),
        Triple("Catch-22", "Catch-3", 1),
        Triple("1984", "2001", -1),
        Triple("99 Bottles", "100 Bottles", -1),
        Triple("Book 2", "Book B", -1),
        Triple("Book", "book", -1),
        Triple("Zebra", "apple", -1),
        Triple("Saga 12345678901234567890", "Saga 9", 1),
        Triple("", "a", -1),
        Triple("same", "same", 0),
    )

    @Test
    fun ordersNumbersByValue() = runBlocking {
        val database = TempFiles.closing("uint", Database(TempFiles.folder("uint").resolve("uint.sqlite").path, emptyList())) { it.close() }
        for ((a, b, want) in cases) {
            val got = database.read { db ->
                db.longs(
                    "SELECT CASE WHEN ?1 = ?2 COLLATE ${UintCollation.NAME} THEN 0 WHEN ?1 < ?2 COLLATE ${UintCollation.NAME} THEN -1 ELSE 1 END",
                    a, b,
                ).single()
            }
            assertEquals(want.toLong(), got, "$a vs $b")
        }
    }
}
