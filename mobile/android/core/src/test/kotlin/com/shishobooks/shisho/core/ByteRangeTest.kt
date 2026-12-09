package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/**
 * The reader's page reads the book a part at a time, as the web reader does
 * with HTTP Range: the book's server answers the part asked for.
 */
class ByteRangeTest {
    @Test
    fun aClosedRange() {
        assertEquals(ByteRange(10, 20), ByteRange.parse("bytes=10-19", size = 100))
    }

    @Test
    fun anOpenEndedRangeRunsToTheEnd() {
        assertEquals(ByteRange(90, 100), ByteRange.parse("bytes=90-", size = 100))
    }

    @Test
    fun anEndPastTheFileIsTheEnd() {
        assertEquals(ByteRange(90, 100), ByteRange.parse("bytes=90-500", size = 100))
    }

    @Test
    fun theLargestEndIsTheEnd() {
        assertEquals(ByteRange(90, 100), ByteRange.parse("bytes=90-${Long.MAX_VALUE}", size = 100))
    }

    @Test
    fun theLastBytes() {
        assertEquals(ByteRange(90, 100), ByteRange.parse("bytes=-10", size = 100))
    }

    @Test
    fun rangesThatCantBeServed() {
        assertNull(ByteRange.parse("bytes=100-", size = 100))
        assertNull(ByteRange.parse("bytes=20-10", size = 100))
        assertNull(ByteRange.parse("bytes=0-1,5-9", size = 100))
        assertNull(ByteRange.parse("items=0-1", size = 100))
        assertNull(ByteRange.parse(null, size = 100))
    }

    /** What a 206 says of the part it carries. */
    @Test
    fun theContentRangeNamesTheLastByte() {
        val range = ByteRange(10, 20)
        assertEquals(10, range.length)
        assertEquals("bytes 10-19/100", range.contentRange(100))
    }
}
