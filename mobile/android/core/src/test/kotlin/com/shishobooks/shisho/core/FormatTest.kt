package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class FormatTest {
    /** A word count in the ballpark, as the web shows it: exact under a thousand, then rounded. */
    @Test
    fun wordsAreRounded() {
        assertEquals("850", Format.compact(850))
        assertEquals("1.5K", Format.compact(1500))
        assertEquals("29K", Format.compact(29327))
        assertEquals("140K", Format.compact(139_549))
        assertEquals("1.2M", Format.compact(1_234_567))
        assertEquals("1M", Format.compact(999_999))
        assertEquals("9.9K", Format.compact(9_940))
        assertEquals("10K", Format.compact(9_999))
    }

    @Test
    fun numbersHaveNoDecimalsTheyDontNeed() = inLocale("en-US") {
        assertEquals("1", Format.number(1.0))
        assertEquals("1.5", Format.number(1.5))
        assertEquals("4.25", Format.rating(17))
        assertEquals("5-7", Format.seriesRange(5.0, 7.0))
        assertEquals("100", Format.number(100.0))
        assertEquals("2.12", Format.number(2.125), "two decimals at most, halves to even")
    }

    /** Ratings, Series Numbers, and the Reading Stats' numbers are written as the device's locale writes them, as the iOS app's are. */
    @Test
    fun numbersFollowTheDevicesLocale() {
        inLocale("de-DE") {
            assertEquals("4,25", Format.rating(17))
            assertEquals("1,5-2", Format.seriesRange(1.5, 2.0))
            assertEquals("1", Format.number(1.0))
            assertEquals("1.200", Format.number(1200.0), "grouped, as iOS groups them")
        }
        inLocale("fr-FR") { assertEquals("3,5", Format.number(3.5)) }
    }

    @Test
    fun lengths() {
        assertEquals("6h 43m", Format.duration(6 * 3600 + 43 * 60.0))
        assertEquals("12m", Format.duration(725.0))
        assertEquals("<1m", Format.duration(30.0))
        assertEquals("1:02:03", Format.clock(3723.0))
        assertEquals("2:03", Format.clock(123.0))
        assertEquals("37%", Format.percent(0.371))
    }

    /** A list of chapters gives every start as wide as its last, so their play buttons and Tracks line up, as on iOS. */
    @Test
    fun aChaptersStartIsAsWideAsTheLast() {
        assertEquals("0:00:00", Format.clock(0.0, asWideAs = 15451.0))
        assertEquals("0:09:26", Format.clock(566.0, asWideAs = 15451.0))
        assertEquals("4:17:31", Format.clock(15451.0, asWideAs = 15451.0))
        assertEquals("00:09:26", Format.clock(566.0, asWideAs = 43200.0), "past ten hours")
        assertEquals("00:05", Format.clock(5.0, asWideAs = 3546.0), "past ten minutes")
        assertEquals("0:05", Format.clock(5.0, asWideAs = 300.0))
        assertEquals("1:02:05", Format.clock(3725.0, asWideAs = 60.0), "longer than the last, as a bad chapter can be")
    }

    @Test
    fun aYearIsReadInUtc() {
        assertEquals("2023", Format.year("2024-01-01T01:00:00+02:00"))
        assertEquals("2024", Format.year("2024-06-01T00:00:00Z"))
        assertNull(Format.year("soon"))
    }
}
