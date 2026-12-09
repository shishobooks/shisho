package com.shishobooks.shisho.core

import kotlin.math.E
import kotlin.math.sqrt
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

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
    fun aPinchZoomsToSixTimesTheFittedSizeOrToTheFullPicture() {
        assertEquals(6f, ImageZoom.most(view, ImageZoom.Size(1000f, 500f)))
        // A picture over six views wide goes on to its own size, as iOS's
        // maximum zoom of max(fit * 6, 1) lets it.
        assertEquals(10f, ImageZoom.most(view, ImageZoom.Size(4000f, 2000f)))
        assertEquals(6f, ImageZoom.most(view, ImageZoom.Size(40f, 80f)))
    }

    @Test
    fun zoomingByAStepKeepsTheMiddleOfTheViewWhereItWas() {
        val zoomed = ImageZoom.stepped(ImageZoom.Zoom(2f, 50f, 100f), 2f, view, view, 6f)
        assertEquals(ImageZoom.Zoom(4f, 100f, 200f), zoomed)
    }

    @Test
    fun zoomingOutByAStepKeepsThePictureWithinItsEdges() {
        // At 6 times, pushed to an edge; at 3 times that offset would show
        // past the picture's edge, so it comes in to the edge.
        val atEdge = ImageZoom.Zoom(6f, ImageZoom.limit(400f, 400f, 6f), -ImageZoom.limit(800f, 800f, 6f))
        val out = ImageZoom.stepped(atEdge, 0.5f, view, view, 6f)
        assertEquals(ImageZoom.Zoom(3f, ImageZoom.limit(400f, 400f, 3f), -ImageZoom.limit(800f, 800f, 3f)), out)
    }

    @Test
    fun aZoomPartWayStaysWithinThePicturesEdges() {
        // A 100 px picture in a 400 px view, from 6 times at its edge to 3
        // times at its edge: halfway, at 4.5 times, the edge is 25 px out,
        // short of the 50 px halfway between the two offsets.
        val small = ImageZoom.Size(100f, 100f)
        val view = ImageZoom.Size(400f, 400f)
        val from = ImageZoom.Zoom(6f, ImageZoom.limit(400f, 100f, 6f), 0f)
        val to = ImageZoom.Zoom(3f, 0f, 0f)
        val halfway = ImageZoom.within(ImageZoom.between(from, to, 0.5f), view, small)
        assertEquals(ImageZoom.Zoom(4.5f, ImageZoom.limit(400f, 100f, 4.5f), 0f), halfway)
    }

    @Test
    fun zoomingByAStepStaysBetweenFittedAndTheMost() {
        assertEquals(ImageZoom.Zoom.Fitted, ImageZoom.stepped(ImageZoom.Zoom(1.5f, 40f, 0f), 0.5f, view, view, 6f))
        assertEquals(6f, ImageZoom.stepped(ImageZoom.Zoom(4f, 0f, 0f), 2f, view, view, 6f).scale)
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

    @Test
    fun withinItsEdgesAZoomedPictureMovesWithTheFinger() {
        assertEquals(150f, ImageZoom.pan(100f, 50f, limit = 300f, view = 400f))
        assertEquals(-250f, ImageZoom.pan(-200f, -50f, limit = 300f, view = 400f))
    }

    @Test
    fun pastAnEdgeItMovesLessTheFurtherItGoes() {
        // UIScrollView's rubber band: 100 past the edge of a 400 view shows (1 - 1 / (100 * 0.55 / 400 + 1)) * 400.
        assertEquals(300f + 48.35f, ImageZoom.pan(300f, 100f, limit = 300f, view = 400f), 0.01f)
        assertEquals(-300f - 48.35f, ImageZoom.pan(-300f, -100f, limit = 300f, view = 400f), 0.01f)
        val first = ImageZoom.pan(300f, 40f, limit = 300f, view = 400f) - 300f
        val second = ImageZoom.pan(300f + first, 40f, limit = 300f, view = 400f) - (300f + first)
        assertTrue(first < 40f && second < first, "$first then $second")
    }

    @Test
    fun aDragPastAnEdgeNeverPullsItAViewAway() {
        var at = 300f
        repeat(500) { at = ImageZoom.pan(at, 40f, limit = 300f, view = 400f) }
        assertTrue(at < 300f + 400f, "$at")
        // And just past the edge it moves about half as far as the finger.
        assertEquals(ImageZoom.RUBBER_BAND, ImageZoom.pan(300f, 1f, limit = 300f, view = 400f) - 300f, 0.01f)
    }

    @Test
    fun aDragThatCrossesAnEdgeMovesFreelyUpToIt() {
        assertEquals(ImageZoom.pan(300f, 40f, limit = 300f, view = 400f), ImageZoom.pan(280f, 60f, limit = 300f, view = 400f), 0.01f)
    }

    @Test
    fun draggingBackRetracesTheSameWay() {
        val out = ImageZoom.pan(250f, 120f, limit = 300f, view = 400f)
        assertEquals(250f, ImageZoom.pan(out, -120f, limit = 300f, view = 400f), 0.01f)
    }

    @Test
    fun alongASideThatFitsThePictureDoesntMove() {
        // As UIScrollView bounces only along a side its content overflows.
        assertEquals(0f, ImageZoom.pan(0f, 50f, limit = 0f, view = 400f))
        assertEquals(0f, ImageZoom.pan(0f, -50f, limit = 0f, view = 400f))
    }

    @Test
    fun aFlickGlidesAsFarAsUIScrollViewsNormalDeceleration() {
        // Speed falls to 0.998 of itself each millisecond, so it covers
        // about half a second of the starting speed in all.
        assertEquals(1000f * 0.998f, ImageZoom.glideSpeed(1000f, 0.001f), 0.01f)
        assertEquals(499.5f, ImageZoom.glide(1000f, 100f), 0.5f)
        assertEquals(-499.5f, ImageZoom.glide(-1000f, 100f), 0.5f)
        assertEquals(0f, ImageZoom.glide(1000f, 0f))
        // It stops once the speed is too low to see.
        val seconds = ImageZoom.glideSeconds(1000f)
        assertTrue(ImageZoom.glideSpeed(1000f, seconds) <= ImageZoom.GLIDE_STOP + 0.01f)
        assertEquals(0f, ImageZoom.glideSeconds(ImageZoom.GLIDE_STOP / 2))
    }

    @Test
    fun aGlideIntoAnEdgeCarriesOnlyALittlePastIt() {
        // A critically damped spring started at speed s travels at most s / (sqrt(stiffness) * e) past the edge.
        val past = { speed: Float -> ImageZoom.bounceSpeed(speed, 800f) / (sqrt(ImageZoom.BOUNCE_STIFFNESS) * E.toFloat()) }
        assertEquals(800f * ImageZoom.MOST_PAST_EDGE, past(100_000f), 0.5f)
        assertEquals(-800f * ImageZoom.MOST_PAST_EDGE, past(-100_000f), 0.5f)
        // A slow one carries as far as its speed takes it.
        assertEquals(200f, ImageZoom.bounceSpeed(200f, 800f))
    }
}
