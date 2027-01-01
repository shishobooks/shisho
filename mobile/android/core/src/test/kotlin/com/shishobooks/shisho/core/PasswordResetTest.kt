package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class PasswordResetTest {
    /**
     * The same checks as the web's, in the same order, so a short password
     * that also doesn't match says it's too short.
     */
    @Test
    fun checksLengthThenMatch() {
        assertEquals(PasswordReset.Problem.TooShort, PasswordReset.problem("short", "other"))
        assertEquals(PasswordReset.Problem.TooShort, PasswordReset.problem("1234567", "1234567"))
        assertEquals(PasswordReset.Problem.Mismatch, PasswordReset.problem("12345678", "12345679"))
        assertNull(PasswordReset.problem("12345678", "12345678"))
    }

    /**
     * The server counts code points, not UTF-16 units, so a password of
     * characters outside the Basic Multilingual Plane isn't taken as twice as
     * long, and an emoji of several code points counts as each.
     */
    @Test
    fun countsAsTheServerDoes() {
        assertEquals(PasswordReset.Problem.TooShort, PasswordReset.problem("😀😀😀😀😀😀😀", "😀😀😀😀😀😀😀"))
        assertNull(PasswordReset.problem("👨‍👩‍👧‍👦x", "👨‍👩‍👧‍👦x"))
    }

    /**
     * bcrypt uses only 72 bytes of a password, so the server refuses a longer
     * one, in UTF-8 bytes: an accented letter takes two.
     */
    @Test
    fun refusesOver72Bytes() {
        val longest = "é".repeat(36)
        val tooLong = "é".repeat(37)
        assertNull(PasswordReset.problem(longest, longest))
        assertEquals(PasswordReset.Problem.TooLong, PasswordReset.problem(tooLong, tooLong))
    }
}
