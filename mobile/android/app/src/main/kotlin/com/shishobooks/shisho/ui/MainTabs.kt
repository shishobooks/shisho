package com.shishobooks.shisho.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.add
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.ShortNavigationBar
import androidx.compose.material3.ShortNavigationBarItem
import androidx.compose.material3.ShortNavigationBarItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.navigation3.runtime.NavEntry
import androidx.navigation3.runtime.rememberDecoratedNavEntries
import androidx.navigation3.runtime.rememberSaveableStateHolderNavEntryDecorator
import androidx.navigation3.ui.NavDisplay
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.KeyboardRules
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.downloadingCount

private val AppTab.icon: Lucide
    get() = when (this) {
        AppTab.Home -> Lucide.House
        AppTab.Library -> Lucide.Library
        AppTab.Lists -> Lucide.List
        AppTab.Downloads -> Lucide.Download
    }

private val AppTab.title: Int
    get() = when (this) {
        AppTab.Home -> R.string.home
        AppTab.Library -> R.string.library
        AppTab.Lists -> R.string.lists
        AppTab.Downloads -> R.string.downloads
    }

/** The test tag, shared with the iOS app. */
private val AppTab.tag: String get() = "tab.${name.lowercase()}"

/**
 * The signed-in app: its tabs, each with its own pages, and the Account
 * sheet any tab opens. The tabs are a bar along the bottom of a phone, even
 * on its side, as iOS and Google's own apps have them, and a rail beside a
 * tablet's pages.
 */
@Composable
fun MainTabs() {
    val model = LocalModel.current
    val rail = Theme.tablet
    val navigationBars = WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)
    var below by remember { mutableIntStateOf(0) }
    var tabBar by remember { mutableIntStateOf(0) }
    // A docked keyboard covers the tab bar, or beside a rail the navigation
    // bar, and the mini player rises by the rest, just above it.
    val density = LocalDensity.current
    val lift = KeyboardRules.lift(WindowInsets.ime.getBottom(density), if (rail) navigationBars.getBottom(density) else tabBar)
    Column(Modifier.fillMaxSize().background(Theme.background).then(if (rail) Modifier.windowInsetsPadding(navigationBars) else Modifier)) {
        Row(Modifier.weight(1f)) {
            if (rail) {
                TabRail()
                Box(Modifier.fillMaxHeight().width(1.dp).background(Theme.border))
            }
            Box(
                Modifier
                    .weight(1f)
                    // The keyboard covers what's below first, so pages make
                    // room only for the rest of it.
                    .consumeWindowInsets(if (rail) navigationBars.add(WindowInsets(bottom = below)) else WindowInsets(bottom = below))
                    .consumeWindowInsets(if (rail) WindowInsets.safeDrawing.only(WindowInsetsSides.Start) else WindowInsets(0))
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
            ) { Pages() }
        }
        Column(Modifier.onSizeChanged { below = it.height }) {
            // What's playing sits above the tabs on every page, as the
            // prototype's mini player does. On a phone's side, it stops at
            // the navigation buttons and the camera cutout, as the tab bar
            // does.
            Column(Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))) {
                MiniPlayer()
                ConnectionStrip(model.connection)
            }
            Spacer(Modifier.height(with(density) { lift.toDp() }))
            if (!rail) Box(Modifier.onSizeChanged { tabBar = it.height }) { TabBar() }
        }
    }
    if (model.showingAccount) AccountSheet()
    if (model.showingPlayer) NowPlayingSheet()
}

@Composable
private fun TabBar() {
    val model = LocalModel.current
    val downloading = downloadsOnTheirWay()
    Column {
        Hairline()
        ShortNavigationBar(containerColor = Theme.background) {
            AppTab.entries.forEach { tab ->
                ShortNavigationBarItem(
                    selected = model.navigation.tab == tab, onClick = { model.choose(tab) }, modifier = Modifier.testTag(tab.tag).tabBadge(tab, downloading),
                    icon = { TabIcon(tab, downloading) }, label = { Text(text(tab.title), style = tabLabel(), maxLines = 1) },
                    colors = ShortNavigationBarItemDefaults.colors(
                        selectedIconColor = Theme.primary, selectedTextColorTopIconPosition = Theme.primary, selectedIndicatorColor = Theme.primary.copy(alpha = 0.14f),
                        unselectedIconColor = Theme.mutedForeground, unselectedTextColor = Theme.mutedForeground,
                    ),
                )
            }
        }
    }
}

/**
 * A tab's label, which grows with the device's text size only so far, as the
 * iOS app's tab bar does, so the four tabs still fit a phone's width.
 */
@Composable
private fun tabLabel() = Type.caption.medium.copy(fontSize = fixed(12.dp * LocalDensity.current.fontScale.coerceAtMost(MAX_TAB_LABEL_SCALE)))

private const val MAX_TAB_LABEL_SCALE = 1.3f

@Composable
private fun TabRail() {
    val model = LocalModel.current
    val downloading = downloadsOnTheirWay()
    NavigationRail(containerColor = Theme.background) {
        AppTab.entries.forEach { tab ->
            NavigationRailItem(
                selected = model.navigation.tab == tab, onClick = { model.choose(tab) }, modifier = Modifier.testTag(tab.tag).tabBadge(tab, downloading),
                icon = { TabIcon(tab, downloading) }, label = { Text(text(tab.title), style = tabLabel(), maxLines = 1) },
                colors = NavigationRailItemDefaults.colors(
                    selectedIconColor = Theme.primary, selectedTextColor = Theme.primary, indicatorColor = Theme.primary.copy(alpha = 0.14f),
                    unselectedIconColor = Theme.mutedForeground, unselectedTextColor = Theme.mutedForeground,
                ),
            )
        }
    }
}

/** How many Downloads are on their way, for the count on the Downloads tab. */
@Composable
private fun downloadsOnTheirWay(): Int = observed("downloading") { downloadingCount(it) }.value ?: 0

/**
 * A tab's icon, with the count of Downloads on their way on the Downloads
 * tab, in the primary color, as the web app's badges are.
 */
@Composable
private fun TabIcon(tab: AppTab, downloading: Int) {
    if (tab != AppTab.Downloads || downloading == 0) {
        FixedIcon(tab.icon, 24.dp)
        return
    }
    BadgedBox(
        badge = {
            Badge(
                Modifier.border(1.5.dp, Theme.background, CircleShape).clearAndSetSemantics {},
                containerColor = Theme.primary, contentColor = Theme.primaryForeground,
            ) { Text(if (downloading > 99) "99+" else downloading.toString(), style = Type.caption.semibold.tabular, maxLines = 1) }
        },
    ) { FixedIcon(tab.icon, 24.dp) }
}

/** Says how many are downloading on the Downloads tab, which its count shows. */
@Composable
private fun Modifier.tabBadge(tab: AppTab, downloading: Int): Modifier {
    if (tab != AppTab.Downloads || downloading == 0) return this
    val words = countOf(R.plurals.downloading_count, downloading)
    return semantics { stateDescription = words }
}

/**
 * Says, across the app, that the account's server can't be reached, and why,
 * while what's on the device keeps working.
 */
@Composable
private fun ConnectionStrip(connection: Connection) {
    AnimatedVisibility(connection != Connection.Online, enter = expandVertically() + fadeIn(), exit = shrinkVertically() + fadeOut()) {
        val spoken = text(if (connection == Connection.Offline) R.string.offline_spoken else R.string.unreachable_spoken)
        Column(Modifier.background(Theme.muted)) {
            Hairline()
            Row(
                Modifier.testTag("connection.bar").fillMaxWidth().heightIn(min = 30.dp).clearAndSetSemantics { contentDescription = spoken },
                Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
            ) {
                FixedIcon(Lucide.WifiOff, 13.dp, tint = Theme.mutedForeground)
                OneLine(text(if (connection == Connection.Offline) R.string.offline else R.string.unreachable), color = Theme.mutedForeground, style = Type.caption.semibold)
            }
        }
    }
}

// Pages

/**
 * The page showing and those under it. Every tab's pages are kept, so each
 * tab is as it was left, and Back from another tab's first screen goes to
 * Home, as Android's tabs do.
 */
@Composable
private fun Pages() {
    val model = LocalModel.current
    val navigation = model.navigation
    val values = remember { PagesValues() }
    val stacks = AppTab.entries.associateWith { tab ->
        val entries = navigation.stack(tab)
        rememberDecoratedNavEntries(
            backStack = entries,
            entryDecorators = listOf(rememberSaveableStateHolderNavEntryDecorator()),
        ) { entry ->
            NavEntry(entry, contentKey = entry.key) {
                CompositionLocalProvider(LocalPageValues provides values.of(entry.key)) { Page(entry.route) }
            }
        }
    }
    SideEffect { values.keepOnly(AppTab.entries.flatMap(navigation::stack).mapTo(mutableSetOf()) { it.key }) }
    val home = AppTab.entries.first()
    val shown = if (navigation.tab == home) stacks.getValue(home) else stacks.getValue(home) + stacks.getValue(navigation.tab)
    NavDisplay(
        entries = shown, onBack = model::back,
        transitionSpec = {
            if (changesTab(initialState.key, targetState.key)) tabChange else slideInHorizontally(slide) { it / 4 } + fadeIn(tween(220)) togetherWith slideOutHorizontally(slide) { -it / 8 } + fadeOut(tween(160))
        },
        popTransitionSpec = {
            if (changesTab(initialState.key, targetState.key)) tabChange else slideInHorizontally(slide) { -it / 8 } + fadeIn(tween(220)) togetherWith slideOutHorizontally(slide) { it / 4 } + fadeOut(tween(160))
        },
        predictivePopTransitionSpec = {
            fadeIn(tween(220)) + scaleIn(tween(220), 0.96f) togetherWith scaleOut(tween(300), 0.9f) + fadeOut(tween(300)) + slideOutHorizontally(tween(300)) { it / 6 }
        },
    )
}

private val slide = tween<IntOffset>(300, easing = FastOutSlowInEasing)
private val tabChange = fadeIn(tween(150)) togetherWith fadeOut(tween(100))

/** A page's key starts with its tab's name. */
private fun changesTab(from: Any, to: Any): Boolean = from.toString().substringBefore('.') != to.toString().substringBefore('.')

@Composable
private fun Page(route: Route) {
    when (route) {
        is Route.Root -> when (route.tab) {
            AppTab.Home -> HomeScreen()
            AppTab.Library -> LibraryScreen()
            AppTab.Lists -> ListsScreen()
            AppTab.Downloads -> DownloadsScreen()
        }
        is Route.Book -> BookScreen(route.id, route.relatedTab, route.initial)
        is Route.File -> FileScreen(route.bookId, route.fileId)
        is Route.Browse -> BrowseScreen(route.kind)
        is Route.Resource -> ResourceScreen(route.kind, route.id, route.name)
        is Route.List -> ListScreen(route.id, route.name, route.localId)
        Route.Search -> SearchScreen()
        Route.DownloadSettings -> DownloadSettingsScreen()
        Route.CurrentlyReading -> CurrentlyReadingScreen()
        Route.RecentReference -> RecentReferenceScreen()
        Route.ToRead -> ToReadScreen()
        Route.ReadingHistory -> ReadingHistoryScreen()
        Route.ReadingStats -> ReadingStatsScreen()
        is Route.StatsFinished -> StatsFinishedScreen(route.filter, route.year)
    }
}

/**
 * The bar on a tab's first screen: the logo, as the web's top bar has it,
 * which the tab's name takes the place of once the page's own heading has
 * scrolled under, then search and the account. Home keeps the logo, which
 * shrinks a little as the page scrolls under it, by collapsed, from 0 at the
 * top to 1.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RootTopBar(title: String, showsTitle: Boolean, collapsed: Float = 0f, actions: @Composable () -> Unit = {}) {
    val model = LocalModel.current
    // A narrow screen, or a large display size, has no room for the full logo.
    val narrow = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.width.toDp() } < 360.dp
    val logo = if (narrow) 21.dp else 26.dp
    Column {
        TopAppBar(
            title = {
                // Both are always there, and only slide and fade, as the page
                // moves: the logo rises out of view as the name rises in.
                val shown by animateFloatAsState(if (showsTitle) 1f else 0f, tween(220), label = "title")
                val travel by animateDpAsState(if (showsTitle) 0.dp else 14.dp, tween(220), label = "travel")
                Box(contentAlignment = Alignment.CenterStart) {
                    Wordmark(
                        logo,
                        Modifier
                            .offset { IntOffset(0, (travel - 14.dp).roundToPx()) }
                            .graphicsLayer {
                                val scale = 1f - 0.18f * collapsed
                                scaleX = scale
                                scaleY = scale
                                transformOrigin = TransformOrigin(0f, 0.5f)
                            }
                            .alpha(1f - shown)
                            .then(if (showsTitle) Modifier.clearAndSetSemantics {} else Modifier),
                    )
                    Text(
                        title, Modifier.offset { IntOffset(0, travel.roundToPx()) }.alpha(shown).then(if (showsTitle) Modifier.semantics { heading() } else Modifier.clearAndSetSemantics {}),
                        style = Type.title3.semibold,
                    )
                }
            },
            actions = {
                actions()
                BarButton(Lucide.Search, text(R.string.search), { model.push(Route.Search) }, Modifier.testTag("search.button"))
                val account = model.session?.account
                if (account != null) {
                    val spoken = text(R.string.account)
                    IconButton({ model.showingAccount = true }, Modifier.testTag("account.button")) {
                        Box(Modifier.semantics { contentDescription = spoken }) { AccountAvatar(account, 30.dp) }
                    }
                }
            },
            windowInsets = topBarInsets(),
            colors = TopAppBarDefaults.topAppBarColors(containerColor = Theme.background, scrolledContainerColor = Theme.background),
        )
        val line by animateFloatAsState(if (showsTitle || collapsed >= 1f) 1f else 0f, label = "line")
        Hairline(Modifier.alpha(line))
    }
}
