package com.shishobooks.shisho.core

/**
 * The cars connected to the app's media session, so the app hears once
 * when a car starts showing it and once when the last one goes, as CarPlay
 * tells the iOS app. A car's browsing and its controls can connect apart,
 * and some go without saying so, so each connection is counted and a
 * disconnect can drop several at once. C tells them apart: the app's is
 * Media3's ControllerInfo.
 */
class CarConnections<C> {
    private var cars = emptySet<C>()

    /** Notes car connecting, and returns whether it's the first, so a car is showing now. */
    fun connected(car: C): Boolean = synchronized(this) {
        val first = cars.isEmpty()
        cars = cars + car
        first
    }

    /** Drops the cars gone matches, and returns whether that left none, so no car is showing now. */
    fun disconnected(gone: (C) -> Boolean): Boolean = synchronized(this) {
        if (cars.isEmpty()) return false
        cars = cars.filterNot(gone).toSet()
        cars.isEmpty()
    }
}
