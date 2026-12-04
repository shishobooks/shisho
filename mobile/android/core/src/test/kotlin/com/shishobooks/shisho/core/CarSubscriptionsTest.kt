package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * A list a car shows is followed while any car shows it, including after a
 * car that browses the older way leaves without unsubscribing.
 */
class CarSubscriptionsTest {
    @Test
    fun followsAListUntilTheLastCarShowingItUnsubscribes() {
        val subscriptions = CarSubscriptions<String>()
        subscriptions.subscribe("recent", "car")
        subscriptions.subscribe("recent", "phone")
        subscriptions.unsubscribe("recent", "car")
        assertEquals(setOf("recent"), subscriptions.lists.value)
        subscriptions.unsubscribe("recent", "phone")
        assertEquals(emptySet(), subscriptions.lists.value)
    }

    @Test
    fun dropsTheListsOfCarsThatWentWithoutUnsubscribing() {
        val subscriptions = CarSubscriptions<String>()
        subscriptions.subscribe("recent", "legacy car")
        subscriptions.subscribe("library", "legacy car")
        subscriptions.subscribe("library", "new car")
        subscriptions.disconnected { it.startsWith("legacy") }
        assertEquals(setOf("library"), subscriptions.lists.value)
    }
}
