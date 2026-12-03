package com.shishobooks.shisho.api

import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import kotlin.test.Test
import kotlin.test.assertEquals

// No other test touches JournalResultKind, so this one's first use is a
// value's: the value's class starts loading its sealed class, whose list of
// values must not catch the value half made.
class EnumInitTest {
    @Test
    fun anEnumFirstUsedThroughAValueStillDecodes() {
        val refused: JournalResultKind = JournalResultKind.Refused
        assertEquals(refused, JournalResultKind.of("refused"))
        assertEquals(JournalResultKind.Accepted, ShishoJson.decodeFromString(JournalResultKind.serializer(), "\"accepted\""))
    }
}
