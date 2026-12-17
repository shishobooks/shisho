package com.shishobooks.shisho.core

/**
 * The collation titles sort by, which reads runs of digits by their value, so
 * `Naruto v2` comes before `Naruto v10` and `v1` equals `v001`: SQLite's
 * uint.c (mobile/android/uint), loaded into every connection as an
 * extension. The server sorts with the same collation (pkg/sqliteconn) and
 * so does the iOS app. It reads a fraction's digits as a whole number, so
 * `v1.25` sorts after `v1.5`.
 */
object UintCollation {
    const val NAME = "uint"

    /** uint.c's entry point. */
    internal const val ENTRY_POINT = "sqlite3_uint_init"

    /**
     * The extension's file: the app's own native library, found by name, or
     * the one core's tests build for the host.
     */
    internal val library: String = System.getProperty("shisho.uintLibrary") ?: "libsqliteuint.so"
}
