package com.shishobooks.shisho.core

import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

class TabNavigationTest {
    private val TabNavigation.routes get() = path(tab).map { it.route }

    /** Home comes first, and the app opens on it. */
    @Test
    fun startsOnHome() {
        assertEquals(AppTab.Home, AppTab.entries.first())
        assertEquals(AppTab.Home, TabNavigation().tab)
        assertEquals(listOf(Route.Root(AppTab.Home)), TabNavigation().stack(AppTab.Home).map { it.route })
    }

    @Test
    fun eachTabKeepsItsOwnPages() {
        val navigation = TabNavigation().push(Route.ToRead).push(Route.Book(1)).select(AppTab.Library).push(Route.Search)
            .push(Route.Browse(ResourceKind.Person)).select(AppTab.Lists).push(Route.Search)
        assertEquals(listOf<Route>(Route.Search), navigation.routes)
        assertEquals(listOf(Route.Search, Route.Browse(ResourceKind.Person)), navigation.select(AppTab.Library).routes)
        assertEquals(listOf(Route.ToRead, Route.Book(1)), navigation.select(AppTab.Home).routes)
    }

    @Test
    fun goingBackToTheFirstScreenLeavesTheOtherTabs() {
        val navigation = TabNavigation(AppTab.Library).push(Route.Search).select(AppTab.Lists).push(Route.Book(1)).popToRoot(AppTab.Library)
        assertEquals(emptyList(), navigation.path(AppTab.Library))
        assertEquals(listOf<Route>(Route.Book(1)), navigation.routes)
        assertEquals(listOf(Route.Root(AppTab.Library)), navigation.stack(AppTab.Library).map { it.route })
    }

    @Test
    fun deletingAListLeavesItsPageOnTheTabItWasOpenedOn() {
        val onLists = TabNavigation().select(AppTab.Lists).push(Route.List(3, "Beach")).push(Route.Book(1)).push(Route.List(3, "Beach"))
        assertEquals(emptyList(), onLists.leaveDeletedList().path(AppTab.Lists))
        // From a Book's related Lists on Home, back to the Book.
        val onHome = TabNavigation().select(AppTab.Lists).push(Route.List(3, "Beach")).select(AppTab.Home).push(Route.Book(1)).push(Route.List(3, "Beach"))
        val left = onHome.leaveDeletedList()
        assertEquals(AppTab.Home, left.tab)
        assertEquals(listOf<Route>(Route.Book(1)), left.routes)
    }

    /** The same page pushed twice keeps a place for each. */
    @Test
    fun pagesPushedTwiceAreApart() {
        val stack = TabNavigation().push(Route.Book(1)).push(Route.Book(1)).path(AppTab.Home)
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
    fun aPageOpenedFromNowPlayingIsntPushedOverItself() {
        val book = TabNavigation().push(Route.Book(1))
        assertEquals(listOf<Route>(Route.Book(1)), book.show(Route.Book(1)).routes, "the page under the player is that page already")
        assertEquals(listOf<Route>(Route.Book(1), Route.Book(2)), book.show(Route.Book(2)).routes)
        assertEquals(listOf<Route>(Route.Book(2)), TabNavigation().show(Route.Book(2)).routes)
    }

    @Test
    fun aResourceIsTheSamePageWhateverItsName() {
        assertEquals(true, Route.Resource(ResourceKind.Tag, 1, "Old").isSamePage(Route.Resource(ResourceKind.Tag, 1, "New")))
        assertEquals(false, Route.Resource(ResourceKind.Tag, 1, "A").isSamePage(Route.Resource(ResourceKind.Genre, 1, "A")))
        // A List made here is the same page by its local id once the server's id arrives.
        assertEquals(true, Route.List(-3, "Trip", "made-here").isSamePage(Route.List(40, "Trip", "made-here")))
        assertEquals(false, Route.List(-3, "Trip").isSamePage(Route.List(40, "Trip")))
    }

    /** Where the user was comes back after Android ends the app. */
    @Test
    fun survivesBeingSaved() {
        val navigation = TabNavigation().push(Route.ReadingHistory).select(AppTab.Lists).push(Route.List(-3, "Beach", "made-here")).push(Route.Book(2))
        val saved = Json.encodeToString(TabNavigation.serializer(), navigation)
        assertEquals(navigation, Json.decodeFromString(TabNavigation.serializer(), saved))
    }

    /**
     * A Book's page opened from a cover shows what the cover knew until the
     * full Book loads. It's the same page as one opened by id, and what it
     * knew isn't kept when the app's state is saved.
     */
    @Test
    fun aBookOpenedFromItsSummaryCarriesIt() {
        val summary = BookSummary(2, 1, "Dune", "Frank Herbert", "", "book", listOf("epub"))
        val route = Route.Book(summary)
        assertEquals(summary, route.initial)
        assertEquals(Route.Book(2), route)
        val navigation = TabNavigation().push(route)
        val restored = Json.decodeFromString(TabNavigation.serializer(), Json.encodeToString(TabNavigation.serializer(), navigation))
        assertEquals(navigation, restored)
        assertEquals(null, (restored.path(AppTab.Home).last().route as Route.Book).initial)
    }
}
