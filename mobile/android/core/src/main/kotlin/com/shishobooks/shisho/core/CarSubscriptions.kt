package com.shishobooks.shisho.core

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * The lists the cars show, by list id, and which cars show each, so a list
 * is followed for changes while any car shows it. C tells cars apart: the
 * app's is Media3's ControllerInfo.
 */
class CarSubscriptions<C> {
    private var cars = emptyMap<String, Set<C>>()
    private val followed = MutableStateFlow<Set<String>>(emptySet())

    /** The ids of the lists any car shows. */
    val lists: StateFlow<Set<String>> = followed.asStateFlow()

    fun subscribe(list: String, car: C) = change { it + (list to it[list].orEmpty() + car) }

    fun unsubscribe(list: String, car: C) = change {
        val left = it[list].orEmpty() - car
        if (left.isNotEmpty()) it + (list to left) else it - list
    }

    /**
     * Drops the lists of the cars gone matches, which left without
     * unsubscribing, as a car that browses the older way does when the
     * phone is unplugged.
     */
    fun disconnected(gone: (C) -> Boolean) = change { lists ->
        lists.mapValues { (_, cars) -> cars.filterNot(gone).toSet() }.filterValues { it.isNotEmpty() }
    }

    private fun change(next: (Map<String, Set<C>>) -> Map<String, Set<C>>) = synchronized(this) {
        cars = next(cars)
        followed.value = cars.keys
    }
}
