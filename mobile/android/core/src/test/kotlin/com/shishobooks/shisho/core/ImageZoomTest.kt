package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * A double tap on a picture from the book zooms it in, bringing the tapped
 * point to the middle as far as the picture's edges allow, and a second
 * zooms it back out, as the iOS app's ZoomView does.
 */
class ImageZoomTest {
    private val view = ImageZoom.Size(400f, 800f)

    @Test
    fun aPictureFitsTheViewKeepingItsShape() {
        assertEquals(ImageZoom.Size(400f, 200f), ImageZoom.fitted(view, ImageZoom.Size(1000f, 500f)))
        assertEquals(ImageZoom.Size(200f, 800f), ImageZoom.fitted(view, ImageZoom.Size(100f, 400f)))
        // A small picture grows to fit, as iOS's fitted zoom does.
        assertEquals(ImageZoom.Size(400f, 800f), ImageZoom.fitted(view, ImageZoom.Size(40f, 80f)))
    }

    @Test
    fun aDoubleTapInTheMiddleZoomsInWithoutMoving() {
        assertEquals(ImageZoom.Zoom(2.5f, 0f, 0f), ImageZoom.doubleTap(ImageZoom.Zoom.Fitted, 200f, 400f, view, view))
    }

    @Test
    fun aDoubleTapBringsThePointTappedToTheMiddle() {
        // 40 left of and 80 above the middle: the zoom moves it 2.5 times
        // as far, and the offset takes it back.
        assertEquals(ImageZoom.Zoom(2.5f, 100f, 200f), ImageZoom.doubleTap(ImageZoom.Zoom.Fitted, 160f, 320f, view, view))
    }

    @Test
    fun aDoubleTapNearAnEdgeStopsAtThePicturesEdge() {
        // The zoomed picture's edge reaches no further in than the view's.
        val limitX = (400f * 2.5f - 400f) / 2
        val limitY = (800f * 2.5f - 800f) / 2
        assertEquals(ImageZoom.Zoom(2.5f, limitX, limitY), ImageZoom.doubleTap(ImageZoom.Zoom.Fitted, 0f, 0f, view, view))
        assertEquals(ImageZoom.Zoom(2.5f, -limitX, -limitY), ImageZoom.doubleTap(ImageZoom.Zoom.Fitted, 400f, 800f, view, view))
    }

    @Test
    fun aWidePictureZoomedInStaysCenteredWhileItsHeightStillFits() {
        // 400 by 200 fitted, 1000 by 500 zoomed: shorter than the view, so it stays in the middle up and down.
        val wide = ImageZoom.Size(400f, 200f)
        assertEquals(ImageZoom.Zoom(2.5f, 125f, 0f), ImageZoom.doubleTap(ImageZoom.Zoom.Fitted, 150f, 350f, view, wide))
    }

    @Test
    fun aDoubleTapWhileZoomedInZoomsBackOut() {
        assertEquals(ImageZoom.Zoom.Fitted, ImageZoom.doubleTap(ImageZoom.Zoom(2.5f, 100f, 200f), 30f, 30f, view, view))
        assertEquals(ImageZoom.Zoom.Fitted, ImageZoom.doubleTap(ImageZoom.Zoom(1.2f, 0f, 0f), 30f, 30f, view, view))
    }

    @Test
    fun aDragIsHeldWithinThePicturesEdges() {
        assertEquals(300f, ImageZoom.limit(view = 400f, fitted = 400f, scale = 2.5f))
        assertEquals(0f, ImageZoom.limit(view = 800f, fitted = 200f, scale = 2.5f))
        assertEquals(100f, ImageZoom.limit(view = 800f, fitted = 200f, scale = 5f))
        assertEquals(0f, ImageZoom.limit(view = 400f, fitted = 400f, scale = 1f))
    }

    @Test
    fun theZoomMovesBetweenTwoPlacesTogether() {
        val from = ImageZoom.Zoom.Fitted
        val to = ImageZoom.Zoom(2.5f, 100f, -200f)
        assertEquals(from, ImageZoom.between(from, to, 0f))
        assertEquals(to, ImageZoom.between(from, to, 1f))
        assertEquals(ImageZoom.Zoom(1.75f, 50f, -100f), ImageZoom.between(from, to, 0.5f))
    }
}
