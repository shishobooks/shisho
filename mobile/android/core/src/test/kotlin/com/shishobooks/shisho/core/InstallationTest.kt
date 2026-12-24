package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

class InstallationTest {
    @Test
    fun aDeviceIsNamedAsItsOwnerNamedIt() {
        assertEquals("Galaxy S23+", Installation.deviceName("Galaxy S23+", "samsung", "SM-S916U"))
        assertEquals("Galaxy S23+", Installation.deviceName("  Galaxy S23+ ", "samsung", "SM-S916U"))
    }

    @Test
    fun withoutAName_itsModelNamesIt() {
        assertEquals("Samsung SM-S916U", Installation.deviceName(null, "samsung", "SM-S916U"))
        assertEquals("Samsung SM-S916U", Installation.deviceName(" ", "samsung", "SM-S916U"))
        assertEquals("Google Pixel 10 Pro", Installation.deviceName(null, "Google", "Pixel 10 Pro"))
        // A model that names its maker doesn't name it twice.
        assertEquals("OnePlus 12", Installation.deviceName(null, "OnePlus", "OnePlus 12"))
    }

    @Test
    fun aNameIsCutToWhatTheServerTakes() {
        assertEquals("a".repeat(100), Installation.deviceName("a".repeat(140), "samsung", "SM-S916U"))
        // An emoji is one character to the server, and is never cut in half.
        assertEquals("a".repeat(99) + "📚", Installation.deviceName("a".repeat(99) + "📚", "samsung", "SM-S916U"))
        assertEquals("a".repeat(99) + "📚", Installation.deviceName("a".repeat(99) + "📚📚", "samsung", "SM-S916U"))
    }

    // A new installation's id comes from the phone's ANDROID_ID, so deleting
    // and reinstalling the app makes the same one, and the server gives it
    // its Device back.
    @Test
    fun aReinstallMakesTheSameId() {
        val id = Installation.newId("c0ffee", "com.shishobooks.shisho") { error("no random id") }
        assertEquals(id, Installation.newId("c0ffee", "com.shishobooks.shisho") { error("no random id") })
        assertEquals(36, id.length)
    }

    // Shisho and Shisho Dev share a signing key, and so an ANDROID_ID, but
    // are separate installations.
    @Test
    fun eachAppOnAPhoneHasItsOwnId() {
        assertNotEquals(
            Installation.newId("c0ffee", "com.shishobooks.shisho") { "" },
            Installation.newId("c0ffee", "com.shishobooks.shisho.dev") { "" },
        )
        assertNotEquals(
            Installation.newId("c0ffee", "com.shishobooks.shisho") { "" },
            Installation.newId("decaf", "com.shishobooks.shisho") { "" },
        )
    }

    @Test
    fun withoutAnAndroidId_itsIdIsRandom() {
        assertEquals("random", Installation.newId(null, "com.shishobooks.shisho") { "random" })
        assertEquals("random", Installation.newId(" ", "com.shishobooks.shisho") { "random" })
    }
}
