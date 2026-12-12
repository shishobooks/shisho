package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** When a car starts and stops showing the app, which syncs as CarPlay does. */
class CarConnectionsTest {
    @Test
    fun theFirstCarConnectsAndTheLastDisconnects() {
        val cars = CarConnections<String>()
        assertTrue(cars.connected("auto browser"))
        assertFalse(cars.connected("auto controls"), "the same car's controls connect apart from its browsing")
        assertFalse(cars.connected("auto browser"), "one connecting again")
        assertFalse(cars.disconnected { it == "auto browser" }, "its controls are still there")
        assertTrue(cars.disconnected { it == "auto controls" })
        assertTrue(cars.connected("auto browser"), "the next drive")
    }

    /** A car that goes without saying so, as Android Auto browsing the older way does, is dropped with every other like it. */
    @Test
    fun carsGoneTogetherDisconnectOnce() {
        val cars = CarConnections<String>()
        cars.connected("legacy browser")
        cars.connected("legacy controls")
        assertTrue(cars.disconnected { it.startsWith("legacy") })
        assertFalse(cars.disconnected { it.startsWith("legacy") }, "nothing was connected")
    }
}
