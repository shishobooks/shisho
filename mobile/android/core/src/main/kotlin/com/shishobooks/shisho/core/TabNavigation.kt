package com.shishobooks.shisho.core

import kotlinx.serialization.Serializable
import kotlinx.serialization.Transient

/** The app's tabs, Home first: signing in lands on it. */
@Serializable
enum class AppTab { Home, Library, Lists, Downloads }

/** A screen on a tab: its first one, or a page pushed on it. */
@Serializable
sealed interface Route {
    /** A tab's first screen, at the bottom of its stack. */
    @Serializable
    data class Root(val tab: AppTab) : Route

    /** relatedTab is the Related tab to open on, as the web carries it along the panel's links. */
    @Serializable
    data class Book(val id: Long, val relatedTab: String? = null) : Route {
        /**
         * What the cover or row it was opened from knew, shown until the
         * full Book loads, as the iOS app's route carries it. It isn't part
         * of which page this is, and isn't kept when the app's state is
         * saved, so a page put back shows once the Book loads.
         */
        @Transient
        var initial: BookSummary? = null
            private set

        constructor(summary: BookSummary, relatedTab: String? = null) : this(summary.id, relatedTab) {
            initial = summary
        }
    }

    /** One of a Book's Files, on its own page. */
    @Serializable
    data class File(val bookId: Long, val fileId: Long) : Route

    /** Every Series, Person, Genre, Tag, or Publisher of the Library picked. */
    @Serializable
    data class Browse(val kind: ResourceKind) : Route

    /** One Series, Person, Genre, Tag, or Publisher, and its Books. */
    @Serializable
    data class Resource(val kind: ResourceKind, val id: Long, val name: String) : Route

    /**
     * localId is the one a List made on this device was made under, known
     * where the page is opened from, which the page follows to the server's
     * id once the feed brings it.
     */
    @Serializable
    data class List(val id: Long, val name: String, val localId: String? = null) : Route

    /** Search over the device's copy. */
    @Serializable
    data object Search : Route

    /** The Download settings, behind the Downloads tab's gear. */
    @Serializable
    data object DownloadSettings : Route

    /** Every Book being read, from Home's shelf. */
    @Serializable
    data object CurrentlyReading : Route

    /** The Reference Books opened on this device lately, from Home's shelf. */
    @Serializable
    data object RecentReference : Route

    /** To Read, in the user's order, from Home's shelf. */
    @Serializable
    data object ToRead : Route

    /** Every Read-through, from Home. */
    @Serializable
    data object ReadingHistory : Route

    /** Reading Stats, with its Overview and Calendar. */
    @Serializable
    data object ReadingStats : Route

    /** The finished Books a Reading Stats breakdown row counts, in year, or all time with null. */
    @Serializable
    data class StatsFinished(val filter: StatsFinishedFilter, val year: Int?) : Route

    /**
     * Whether two routes open the same page: the same Book or resource by id,
     * though the name a route holds may have changed since.
     */
    fun isSamePage(other: Route): Boolean = when {
        this is Book && other is Book -> id == other.id
        this is Resource && other is Resource -> kind == other.kind && id == other.id
        this is List && other is List -> id == other.id || (localId != null && localId == other.localId)
        else -> this == other
    }
}

/**
 * The tab showing and each tab's own pages, each kept as the user moves
 * between tabs.
 */
@Serializable
data class TabNavigation(val tab: AppTab = AppTab.Home, private val paths: Map<AppTab, List<Entry>> = emptyMap(), private val pushed: Int = 0) {
    /**
     * A page on a tab. Its key sets it apart from the same page pushed again
     * further up, so each keeps its own scroll.
     */
    @Serializable
    data class Entry(val route: Route, val key: String)

    /** The screens on tab, its first one included. */
    fun stack(tab: AppTab): List<Entry> = listOf(Entry(Route.Root(tab), tab.name)) + path(tab)

    /** The pages pushed on tab. */
    fun path(tab: AppTab): List<Entry> = paths[tab].orEmpty()

    fun select(tab: AppTab): TabNavigation = copy(tab = tab)

    /** Opens route on the tab showing. */
    fun push(route: Route): TabNavigation =
        copy(paths = paths + (tab to path(tab) + Entry(route, "${tab.name}.$pushed")), pushed = pushed + 1)

    /**
     * Opens route from over the tab, as Now Playing does as it closes:
     * pushed unless it's the page showing under it already.
     */
    fun show(route: Route): TabNavigation = if (path(tab).lastOrNull()?.route?.isSamePage(route) == true) this else push(route)

    fun pop(): TabNavigation = copy(paths = paths + (tab to path(tab).dropLast(1)))

    fun popToRoot(tab: AppTab): TabNavigation = copy(paths = paths + (tab to emptyList()))

    /**
     * Away from the page of a List just deleted: to the Lists tab's first
     * screen when it's on the Lists tab, or else back to the page it was
     * opened from, such as a Book's.
     */
    fun leaveDeletedList(): TabNavigation = if (tab == AppTab.Lists) popToRoot(AppTab.Lists) else pop()

    /**
     * Opens a page from one of its own pages, such as a Book from its File's:
     * back to it when it's the screen before, rather than a second copy on
     * top.
     */
    fun returnTo(route: Route): TabNavigation {
        val before = path(tab).let { it.getOrNull(it.size - 2) }
        return if (before != null && before.route.isSamePage(route)) pop() else push(route)
    }
}
