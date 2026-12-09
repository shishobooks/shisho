package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * A picture from the book, shown on its own, closes on a drag up or down,
 * with the iOS app's distance, speed, and fade.
 */
class ImageDismissTest {
    @Test
    fun aDragPastTheDistanceClosesEitherWay() {
        assertTrue(ImageDismiss.closes(drag = 141f, speed = 0f))
        assertTrue(ImageDismiss.closes(drag = -141f, speed = 0f))
        assertFalse(ImageDismiss.closes(drag = 140f, speed = 0f))
        assertFalse(ImageDismiss.closes(drag = -140f, speed = 0f))
    }

    @Test
    fun aFlickClosesEitherWayShortOfTheDistance() {
        assertTrue(ImageDismiss.closes(drag = 20f, speed = 901f))
        assertTrue(ImageDismiss.closes(drag = -20f, speed = -901f))
        assertFalse(ImageDismiss.closes(drag = 20f, speed = 900f))
    }

    @Test
    fun theBackdropFadesOverTwiceTheDistanceEitherWay() {
        assertEquals(0f, ImageDismiss.fade(0f))
        assertEquals(0.5f, ImageDismiss.fade(140f))
        assertEquals(0.5f, ImageDismiss.fade(-140f))
        assertEquals(1f, ImageDismiss.fade(-600f))
    }

    @Test
    fun onlyAMostlyUpOrDownDragClosesIt() {
        assertTrue(ImageDismiss.isDismissing(dx = 10f, dy = 16f))
        assertTrue(ImageDismiss.isDismissing(dx = -10f, dy = -16f))
        assertFalse(ImageDismiss.isDismissing(dx = 10f, dy = 15f))
        assertFalse(ImageDismiss.isDismissing(dx = 30f, dy = 2f))
    }
}
