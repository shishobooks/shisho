package com.shishobooks.shisho.core

import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

class TabNavigationTest {
    private val TabNavigation.routes get() = path(tab).map { it.route }

    @Test
    fun eachTabKeepsItsOwnPages() {
        val navigation = TabNavigation().push(Route.Search).push(Route.Browse(ResourceKind.Person)).select(AppTab.Lists).push(Route.Search)
        assertEquals(listOf<Route>(Route.Search), navigation.routes)
        assertEquals(listOf(Route.Search, Route.Browse(ResourceKind.Person)), navigation.select(AppTab.Library).routes)
    }

    @Test
    fun goingBackToTheFirstScreenLeavesTheOtherTabs() {
        val navigation = TabNavigation().push(Route.Search).select(AppTab.Lists).push(Route.Book(1)).popToRoot(AppTab.Library)
        assertEquals(emptyList(), navigation.path(AppTab.Library))
        assertEquals(listOf<Route>(Route.Book(1)), navigation.routes)
        assertEquals(listOf(Route.Root(AppTab.Library)), navigation.stack(AppTab.Library).map { it.route })
    }

    /** The same page pushed twice keeps a place for each. */
    @Test
    fun pagesPushedTwiceAreApart() {
        val stack = TabNavigation().push(Route.Book(1)).push(Route.Book(1)).path(AppTab.Library)
        assertNotEquals(stack[0].key, stack[1].key)
    }

    @Test
    fun returningToTheScreenBeforeGoesBackToIt() {
        val book = TabNavigation().push(Route.Book(1, relatedTab = "author")).push(Route.File(1, 10))
        assertEquals(listOf<Route>(Route.Book(1, relatedTab = "author")), book.returnTo(Route.Book(1)).routes)

        val elsewhere = TabNavigation().push(Route.Search).push(Route.File(1, 10))
        assertEquals(listOf(Route.Search, Route.File(1, 10), Route.Book(1)), elsewhere.returnTo(Route.Book(1)).routes)
    }

    @Test
    fun aResourceIsTheSamePageWhateverItsName() {
        assertEquals(true, Route.Resource(ResourceKind.Tag, 1, "Old").isSamePage(Route.Resource(ResourceKind.Tag, 1, "New")))
        assertEquals(false, Route.Resource(ResourceKind.Tag, 1, "A").isSamePage(Route.Resource(ResourceKind.Genre, 1, "A")))
    }

    /** Where the user was comes back after Android ends the app. */
    @Test
    fun survivesBeingSaved() {
        val navigation = TabNavigation().push(Route.List(3, "Beach")).select(AppTab.Lists).push(Route.Book(2))
        val saved = Json.encodeToString(TabNavigation.serializer(), navigation)
        assertEquals(navigation, Json.decodeFromString(TabNavigation.serializer(), saved))
    }
}
