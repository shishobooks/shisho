package com.shishobooks.shisho.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.layout.Placeable
import androidx.compose.ui.layout.SubcomposeLayout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.dismiss
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AudioChapters
import com.shishobooks.shisho.core.Bookmark
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ListenProgress
import com.shishobooks.shisho.core.ListeningFile
import com.shishobooks.shisho.core.NowPlayingLayout
import com.shishobooks.shisho.core.PlaybackSpeed
import com.shishobooks.shisho.core.PlayerPeople
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.ServerPlace
import com.shishobooks.shisho.player.AudioPlayer
import com.shishobooks.shisho.player.PlayerProblem
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlin.math.sin

// Pieces

/**
 * A control a flow finds by its id and its words together, so both are on
 * one node, with its role and its tap restated (mobile/AGENTS.md).
 */
@Composable
fun Control(
    tag: String, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, scale: Float = 0.9f,
    shape: Shape = CircleShape, hint: String? = null, selected: Boolean = false, role: Role = Role.Button, onLongClick: (() -> Unit)? = null,
    content: @Composable BoxScope.() -> Unit,
) {
    Box(
        modifier
            .testTag(tag)
            .clearAndSetSemantics {
                contentDescription = label
                this.role = role
                // Android reports selected as selected only on a tab, and as checked otherwise.
                if (selected) this.selected = true
                if (!enabled) disabled()
                onClick(hint) {
                    if (enabled) onClick()
                    enabled
                }
                if (onLongClick != null && enabled) {
                    onLongClick {
                        onLongClick()
                        true
                    }
                }
            }
            .then(if (enabled) Modifier.pressable(scale = scale, shape = shape, onLongClick = onLongClick, onClick = onClick) else Modifier.alpha(0.5f)),
        Alignment.Center, content = content,
    )
}

/** Three bars that bounce while audio plays and rest when it doesn't, as variant E marks what's playing. */
@Composable
fun PlayingIndicator(playing: Boolean, height: Dp = 11.dp, color: Color = Theme.primary) {
    val time = if (playing) {
        val transition = rememberInfiniteTransition(label = "playing")
        transition.animateFloat(0f, 6.2832f, infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Restart), label = "phase").value
    } else {
        0f
    }
    Row(Modifier.height(height).clearAndSetSemantics {}, Arrangement.spacedBy(2.dp), Alignment.Bottom) {
        for (bar in 0 until 3) {
            val scale = if (playing) 0.35f + 0.65f * abs(sin(time + bar * 2.1f)) else 0.35f
            Box(Modifier.width(2.5.dp).height(height * scale).background(color, RoundedCornerShape(1.dp)))
        }
    }
}

/** The skip buttons' icon, as the web player draws it: the rotate arrow around the seconds it skips. */
@Composable
fun SkipIcon(forward: Boolean, seconds: Double, size: Dp) {
    Box(contentAlignment = Alignment.Center) {
        FixedIcon(if (forward) Lucide.RotateCw else Lucide.RotateCcw, size)
        Text(
            seconds.toInt().toString(), Modifier.offset(y = size * 0.02f),
            style = Type.geist(fixed(size * 0.3f)).copy(fontWeight = FontWeight.Bold).tabular,
        )
    }
}

/** What the player says about a problem. */
@Composable
private fun problemText(problem: PlayerProblem): String = when (problem) {
    is PlayerProblem.NeedsConnection -> text(if (problem.connection == Connection.Offline) R.string.audiobook_offline else R.string.audiobook_unreachable)
    PlayerProblem.CouldNotPlay -> text(R.string.audiobook_failed)
    PlayerProblem.UnsupportedAudio -> text(R.string.audiobook_unsupported)
}

/** The tint of what's playing, from its cover, for the mini player and Now Playing. */
@Composable
private fun rememberTint(): Pair<Color?, (ImageBitmap) -> Unit> {
    var tint by remember { mutableStateOf<Color?>(null) }
    val scope = rememberCoroutineScope()
    return tint to { image -> scope.launch { tint = averageColor(image) } }
}

// The mini player

/**
 * What's playing, docked above the tabs: tinted by the cover, with the
 * playing indicator, a skip back, and play and pause. Tapping it opens Now
 * Playing; paused, it swipes down out of the way.
 */
@Composable
fun MiniPlayer() {
    val model = LocalModel.current
    val player = model.session?.player
    val file = player?.file
    AnimatedVisibility(file != null, enter = slideInVertically { it } + fadeIn(), exit = slideOutVertically { it } + fadeOut()) {
        if (player != null && file != null) MiniPlayerBar(player, file)
    }
}

@Composable
private fun MiniPlayerBar(player: AudioPlayer, file: ListeningFile) {
    val model = LocalModel.current
    val (tint, onImage) = rememberTint()
    var drag by remember { mutableFloatStateOf(0f) }
    val dismissLabel = text(R.string.dismiss)
    val background by animateColorAsState((tint ?: Theme.primary).copy(alpha = if (tint == null) 0.08f else 0.22f), label = "tint")
    Box(
        Modifier
            .testTag("miniplayer")
            .padding(start = 8.dp, end = 8.dp, top = 6.dp, bottom = 6.dp)
            .offset { IntOffset(0, drag.roundToInt()) }
            .alpha(1f - (drag / 300f).coerceIn(0f, 1f) * 0.6f)
            .draggable(
                rememberDraggableState { delta -> drag = (drag + if (player.showsPlaying) delta * 0.2f else delta).coerceAtLeast(0f) },
                Orientation.Vertical,
                onDragStopped = { velocity ->
                    if (!player.showsPlaying && (drag > 120f || velocity > 1200f)) player.dismiss()
                    drag = 0f
                },
            )
            .semantics { customActions = listOf(CustomAccessibilityAction(dismissLabel) { if (!player.showsPlaying) player.dismiss(); true }) }
            .shadow(10.dp, Theme.cardShape)
            .clip(Theme.cardShape)
            .background(Theme.card)
            .background(background)
            .border(1.dp, (tint ?: Theme.border).copy(alpha = 0.35f), Theme.cardShape),
    ) {
        Row(Modifier.heightIn(min = 60.dp).padding(start = 9.dp, end = 6.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            val chapter = player.chapterTitle
            Control(
                "miniplayer.open", listOfNotNull(file.book.title, chapter ?: file.book.authors).joinToString(", "), { model.showPlayer(true) },
                Modifier.weight(1f), scale = 0.98f, shape = Theme.controlShape, hint = text(R.string.opens_player),
            ) {
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                    Box(Modifier.size(42.dp).clip(Theme.shape), Alignment.Center) { Cover(file.book, 42.dp, file = CoverFile(file.fileId, file.fileType, file.coverVersion), onImage = onImage) }
                    Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                        OneLine(file.book.title, style = Type.subheadline.semibold)
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                            PlayingIndicator(player.showsPlaying && !player.isBuffering)
                            OneLine(chapter ?: file.book.authors, color = Theme.foreground.copy(alpha = 0.66f), style = Type.footnote)
                        }
                    }
                }
            }
            Control("miniplayer.skipBack", countOf(R.plurals.back_seconds, player.backInterval.toInt()), player::skipBack, Modifier.size(44.dp)) {
                SkipIcon(false, player.backInterval, 26.dp)
            }
            Control("miniplayer.playPause", text(if (player.showsPlaying) R.string.pause else R.string.play), player::togglePlay, Modifier.size(44.dp)) {
                FixedIcon(if (player.showsPlaying) Lucide.PauseFill else Lucide.PlayFill, 22.dp)
            }
        }
        // How far through the File playback is.
        val fraction = if (file.duration > 0) (player.position / file.duration).toFloat().coerceIn(0f, 1f) else 0f
        Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(2.dp).background(Theme.foreground.copy(alpha = 0.1f))) {
            Box(Modifier.fillMaxWidth(fraction).fillMaxHeight().background(Theme.primary))
        }
    }
}

// Now Playing

/**
 * Now Playing, as a sheet over the screen it came from: variant E's most
 * expressive screen. The cover's color washes it, the artwork is large,
 * and the controls are big.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NowPlayingSheet() {
    val model = LocalModel.current
    val player = model.session?.player
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    val close: () -> Unit = { scope.launch { state.hide() }.invokeOnCompletion { model.showPlayer(false) } }
    // Its File gone, as when a sync removes it, Now Playing closes rather
    // than showing nothing. Only once it had one: a File opening arrives a
    // moment after the sheet does.
    val playing = player?.file != null
    var hadFile by remember { mutableStateOf(playing) }
    LaunchedEffect(playing) {
        if (playing) hadFile = true else if (hadFile) close()
    }
    val (tint, onImage) = rememberTint()
    // The sheet draws its own handle and top inset on its container, above
    // the content, so the wash starts at the top only when the content
    // draws them itself.
    ModalBottomSheet(
        { model.showPlayer(false) }, Modifier.fillMaxHeight(), state, containerColor = Color.Transparent, contentColor = Theme.foreground,
        tonalElevation = 0.dp, shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp), dragHandle = null,
        contentWindowInsets = { WindowInsets(0) },
    ) {
        val wash by animateColorAsState(tint ?: Theme.primary, tween(500), label = "wash")
        Column(
            Modifier
                .testIds()
                .fillMaxSize()
                .background(Theme.background)
                .background(Brush.verticalGradient(0f to wash.copy(alpha = if (tint == null) 0.12f else 0.55f), 0.55f to wash.copy(alpha = if (tint == null) 0.04f else 0.2f), 1f to Color.Transparent))
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal)),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            // The sheet's own handle closes it on a tap and offers TalkBack
            // a dismiss action; drawn here, it needs both given back.
            val closeLabel = text(R.string.close_player)
            BottomSheetDefaults.DragHandle(
                Modifier
                    .testTag("player.handle")
                    .clickable(interactionSource = null, indication = null, onClickLabel = closeLabel, onClick = close)
                    .semantics(mergeDescendants = true) {
                        dismiss(closeLabel) {
                            close()
                            true
                        }
                    },
            )
            Box(Modifier.weight(1f).fillMaxWidth(), Alignment.TopCenter) {
                val file = player?.file
                if (player == null || file == null) {
                    EmptyNotice(text(R.string.nothing_playing), Lucide.Headphones)
                } else {
                    NowPlaying(player, file, close, onImage)
                }
            }
        }
    }
}

@Composable
private fun NowPlaying(player: AudioPlayer, file: ListeningFile, close: () -> Unit, onImage: (ImageBitmap) -> Unit) {
    val model = LocalModel.current
    // The chapters and Bookmarks sheet, open at a tab.
    var list by remember { mutableStateOf<PlayerListTab?>(null) }
    // The Bookmark just added, which the toast offers a note for, and the one being noted.
    var added by remember { mutableStateOf<Bookmark?>(null) }
    var noting by remember { mutableStateOf<Bookmark?>(null) }
    val view = LocalView.current
    val resources = LocalResources.current
    // A drag of the scrubber is under way, which holds the artwork's size.
    var dragging by remember(file.fileId) { mutableStateOf(false) }
    Box(Modifier.fillMaxSize()) {
        NowPlayingPage(
            dragging = dragging,
            header = { Header(player, file, close, showBookmarks = { list = PlayerListTab.Bookmarks }) { route -> model.showFromPlayer(route) } },
            notices = {
                Column {
                    player.offer?.let { offer ->
                        PlaceOfferBanner(offer, player::acceptOffer, player::dismissOffer, Modifier.padding(top = 12.dp))
                    }
                    player.problem?.let { problem ->
                        NoticeCard(problemText(problem), Lucide.TriangleAlert, Modifier.padding(top = 12.dp).testTag("player.error"), Theme.destructive)
                    }
                }
            },
            artwork = { side ->
                Box(Modifier.fillMaxWidth(), Alignment.Center) {
                    Cover(file.book, side, file = CoverFile(file.fileId, file.fileType, file.coverVersion), large = true, onImage = onImage)
                }
            },
            titles = { Titles(file) { route -> model.showFromPlayer(route) } },
            position = { NowPlayingPosition(player, file, dragging = { dragging = it }) { list = PlayerListTab.Chapters } },
            transport = { Transport(player) },
            tools = {
                PlayerToolbar(
                    player,
                    addBookmark = {
                        player.addBookmark { bookmark ->
                            if (bookmark != null) {
                                added = bookmark
                                view.announceForAccessibility(resources.getString(R.string.bookmark_added_at, Format.clock(bookmark.seconds)))
                            }
                        }
                    },
                    showChapters = { list = PlayerListTab.Chapters },
                )
            },
        )
        BookmarkToast(added, Modifier.align(Alignment.TopCenter), gone = { added = null }) { bookmark ->
            added = null
            noting = bookmark
        }
    }
    list?.let { tab -> PlayerListSheet(player, tab) { list = null } }
    noting?.let { bookmark ->
        NoteDialog(
            text(R.string.add_a_note), text(R.string.at_time, Format.clock(bookmark.seconds)), "", Triple("bookmark.note", "bookmark.saveNote", "bookmark.cancelNote"),
            dismiss = { noting = null },
        ) { note ->
            player.editBookmark(bookmark, note)
            noting = null
        }
    }
}

private enum class PagePart { Header, Notices, Artwork, Titles, Position, Transport, Tools }

/** The artwork's side when the page last measured, which a drag of the scrubber holds. */
private class HeldArtwork {
    var side: Float? = null
}

/**
 * Now Playing's page, fitted to the sheet: everything but the artwork is
 * measured first, and the artwork takes the room left, at the iOS app's
 * sizes ([NowPlayingLayout]), so the tools stay on screen without
 * scrolling. Room past the artwork's largest spreads above the transport
 * and the tools, and on a tablet around the artwork too. Only when the rest
 * doesn't fit beside the smallest artwork, as at large text sizes, is the
 * page taller than the sheet, and then it scrolls.
 *
 * While the scrubber is [dragging], the artwork keeps its size: the time
 * left under the scrubber can wrap to a second line partway through a drag,
 * and the artwork above shrinking then would move the scrubber under the
 * finger. The page catches up when the drag ends.
 */
@Composable
private fun NowPlayingPage(
    dragging: Boolean,
    header: @Composable () -> Unit,
    notices: @Composable () -> Unit,
    artwork: @Composable (Dp) -> Unit,
    titles: @Composable () -> Unit,
    position: @Composable () -> Unit,
    transport: @Composable () -> Unit,
    tools: @Composable () -> Unit,
) {
    val tablet = Theme.tablet
    val largeText = Theme.largeText
    val held = remember { HeldArtwork() }
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val space = maxHeight
        val column = if (tablet) 640.dp else 560.dp
        Box(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), Alignment.TopCenter) {
            SubcomposeLayout(
                Modifier
                    .widthIn(max = column)
                    .fillMaxWidth()
                    .heightIn(min = space)
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom))
                    .padding(horizontal = 22.dp)
                    .padding(bottom = 8.dp),
            ) { constraints ->
                val loose = Constraints(maxWidth = constraints.maxWidth)
                fun measure(part: PagePart, content: @Composable () -> Unit) = subcompose(part, content).map { it.measure(loose) }
                val headerPart = measure(PagePart.Header, header)
                val noticesPart = measure(PagePart.Notices, notices)
                val titlesPart = measure(PagePart.Titles, titles)
                val positionPart = measure(PagePart.Position, position)
                val transportPart = measure(PagePart.Transport, transport)
                val toolsPart = measure(PagePart.Tools, tools)
                val aboveArtwork = 12.dp.roundToPx()
                val aboveTransport = 12.dp.roundToPx()
                val aboveTools = 16.dp.roundToPx()
                val rest = listOf(headerPart, noticesPart, titlesPart, positionPart, transportPart, toolsPart).sumOf { part -> part.sumOf { it.height } } +
                    aboveArtwork + aboveTransport + aboveTools
                val layout = NowPlayingLayout.of(
                    room = constraints.minHeight.toDp().value, rest = rest.toDp().value, width = constraints.maxWidth.toDp().value,
                    space = space.value, tablet = tablet, largeText = largeText, noticeHeight = noticesPart.sumOf { it.height }.toDp().value,
                )
                val side = held.side?.takeIf { dragging } ?: layout.artwork
                held.side = side
                val artworkPart = subcompose(PagePart.Artwork) { artwork(side.dp) }.map { it.measure(loose) }
                val content = rest + artworkPart.sumOf { it.height }
                // The gaps that share the spare room: around a tablet's artwork, and above the transport and the tools.
                val share = max(0, constraints.minHeight - content) / (if (tablet) 4 else 2)
                layout(constraints.maxWidth, max(constraints.minHeight, content)) {
                    var y = 0
                    fun place(placeables: List<Placeable>) = placeables.forEach {
                        it.placeRelative(0, y)
                        y += it.height
                    }
                    place(headerPart)
                    place(noticesPart)
                    y += aboveArtwork + if (tablet) share else 0
                    place(artworkPart)
                    y += if (tablet) share else 0
                    place(titlesPart)
                    place(positionPart)
                    y += aboveTransport + share
                    place(transportPart)
                    y += aboveTools + share
                    place(toolsPart)
                }
            }
        }
    }
}

/** Says a Bookmark was added, offering to add a note to it, for a few seconds. */
@Composable
private fun BookmarkToast(added: Bookmark?, modifier: Modifier, gone: () -> Unit, addNote: (Bookmark) -> Unit) {
    // What it showed, while it animates away.
    var shown by remember { mutableStateOf(added) }
    LaunchedEffect(added) {
        if (added == null) return@LaunchedEffect
        shown = added
        delay(4_000)
        gone()
    }
    AnimatedVisibility(added != null, modifier, enter = slideInVertically { -it } + fadeIn(), exit = slideOutVertically { -it } + fadeOut()) {
        val bookmark = added ?: shown ?: return@AnimatedVisibility
        Row(
            Modifier
                // Under the header, so its controls stay in reach.
                .padding(top = 64.dp)
                .testTag("bookmark.toast")
                .shadow(10.dp, CircleShape)
                .background(Color(0xFF121212), CircleShape)
                .padding(horizontal = 14.dp, vertical = 4.dp),
            Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
        ) {
            Text(text(R.string.bookmark_added_at, Format.clock(bookmark.seconds)), color = Color.White, style = Type.footnote.medium.tabular)
            Text(
                text(R.string.add_note),
                Modifier
                    .testTag("bookmark.addNote")
                    .heightIn(min = 40.dp)
                    .clickable(role = Role.Button) { addNote(bookmark) }
                    .wrapContentHeight(Alignment.CenterVertically),
                Color.White, style = Type.footnote.semibold.copy(textDecoration = TextDecoration.Underline),
            )
        }
    }
}

/** Close, the Book's Series (or title) leading to its page, and the player's menu with the output picker beside it. */
@Composable
private fun Header(player: AudioPlayer, file: ListeningFile, close: () -> Unit, showBookmarks: () -> Unit, open: (Route) -> Unit) {
    Box(Modifier.fillMaxWidth().padding(top = 6.dp), Alignment.Center) {
        Control(
            "player.book", text(R.string.go_to_book, file.book.title), { open(Route.Book(file.book)) },
            Modifier.padding(horizontal = 96.dp), scale = 0.96f, shape = Theme.controlShape,
        ) {
            Row(Modifier.heightIn(min = 40.dp).padding(horizontal = 10.dp), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
                file.series?.number?.let { SeriesNumberBadge(Format.seriesRange(it, file.series?.numberEnd)) }
                OneLine(file.series?.name ?: file.book.title, style = Type.footnote.semibold)
            }
        }
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
            Control("player.close", text(R.string.close_player), close, Modifier.size(44.dp)) { RoundIcon(Lucide.ChevronDown, 22.dp) }
            Spacer(Modifier.weight(1f))
            OutputButton()
            PlayerMenu(player, showBookmarks)
        }
    }
}

/**
 * The title, and "Author · Narrated by Narrator", each name linked to its
 * Person's page. At most two of each, then "+N more", which shows them all.
 */
@Composable
private fun Titles(file: ListeningFile, open: (Route) -> Unit) {
    var all by rememberSaveable(file.fileId) { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(top = 22.dp), Arrangement.spacedBy(5.dp)) {
        Text(
            file.book.title, Modifier.testTag("player.title").semantics { heading() },
            style = Type.geist(26.sp).copy(fontWeight = FontWeight.ExtraBold, letterSpacing = (-0.8).sp, lineHeight = 31.sp),
            maxLines = 2, overflow = TextOverflow.Ellipsis,
        )
        // Each Person once, though they may have several roles.
        val authors = file.authors.distinctBy { it.personId }
        val narratedBy = text(R.string.narrated_by)
        if (authors.isNotEmpty() || file.narrators.isNotEmpty()) {
            val cut = PlayerPeople.cut(authors.size, file.narrators.size, all)
            // Their Persons can be missing while a catalog downloads again: the names show without links then.
            val linked = file.narratorIds.size == file.narrators.size
            val more = countOf(R.plurals.more_people, cut.hidden)
            val less = text(R.string.show_less)
            val primary = Theme.primary
            val byline = linkedText {
                links(authors.take(cut.limit).map { Route.Resource(ResourceKind.Person, it.personId, it.name) to it.name }, open)
                if (file.narrators.isNotEmpty()) {
                    if (authors.isNotEmpty()) muted(" · ")
                    muted(narratedBy)
                    file.narrators.take(cut.limit).forEachIndexed { index, name ->
                        if (index > 0) muted(", ")
                        if (linked) link(name, Route.Resource(ResourceKind.Person, file.narratorIds[index], name), open) else muted(name)
                    }
                }
                if (cut.hidden > 0) {
                    muted(" ")
                    action(more, primary) { all = true }
                } else if (cut.collapsible) {
                    muted(" ")
                    action(less, primary) { all = false }
                }
            }
            val style = Type.subheadline.copy(color = Theme.foreground.copy(alpha = 0.7f))
            if (all) {
                // In a box that scrolls on its own, so the controls stay where they are.
                Box(Modifier.heightIn(max = with(LocalDensity.current) { (72 * fontScale).dp }).verticalScroll(rememberScrollState())) {
                    Text(byline, Modifier.testTag("player.byline"), style = style)
                }
            } else {
                Text(byline, Modifier.testTag("player.byline"), style = style)
            }
        }
    }
}

/** Previous chapter, back, play and pause, forward, and next chapter. */
@Composable
private fun Transport(player: AudioPlayer, modifier: Modifier = Modifier) {
    Row(modifier.fillMaxWidth(), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Control("player.prevChapter", text(R.string.previous_chapter), player::previousChapter, Modifier.size(48.dp)) { FixedIcon(Lucide.SkipBack, 24.dp) }
        Control("player.skipBack", countOf(R.plurals.back_seconds, player.backInterval.toInt()), player::skipBack, Modifier.size(48.dp)) {
            SkipIcon(false, player.backInterval, 34.dp)
        }
        Control("player.playPause", text(if (player.showsPlaying) R.string.pause else R.string.play), player::togglePlay, Modifier.size(76.dp)) {
            Box(
                Modifier.size(72.dp).shadow(16.dp, CircleShape, ambientColor = Theme.primary, spotColor = Theme.primary).background(Theme.primary, CircleShape),
                Alignment.Center,
            ) {
                // The triangle's weight sits left of its box's center.
                FixedIcon(if (player.showsPlaying) Lucide.PauseFill else Lucide.PlayFill, 30.dp, Modifier.offset(x = if (player.showsPlaying) 0.dp else 2.dp), Theme.primaryForeground)
            }
        }
        Control("player.skipForward", countOf(R.plurals.forward_seconds, player.forwardInterval.toInt()), player::skipForward, Modifier.size(48.dp)) {
            SkipIcon(true, player.forwardInterval, 34.dp)
        }
        Control("player.nextChapter", text(R.string.next_chapter), player::nextChapter, Modifier.size(48.dp)) { FixedIcon(Lucide.SkipForward, 24.dp) }
    }
}

/**
 * Offers another device's place without jumping to it (#912), in the
 * player, or in the reader when reading. Its tags start with the same
 * prefix on every platform.
 */
@Composable
fun PlaceOfferBanner(offer: ServerPlace, accept: () -> Unit, dismiss: () -> Unit, modifier: Modifier = Modifier, reading: Boolean = false) {
    val web = offer.source == "web_reader"
    val device = offer.deviceName?.trim()?.takeIf(String::isNotEmpty)
    val message = if (reading) {
        val percent = Format.percent(offer.percentage)
        when {
            web -> text(R.string.offer_read_web, percent)
            device != null -> text(R.string.offer_read_device, percent, device)
            else -> text(R.string.offer_read_other, percent)
        }
    } else {
        val time = Format.clock(offer.seconds)
        when {
            web -> text(R.string.offer_web, time)
            device != null -> text(R.string.offer_device, time, device)
            else -> text(R.string.offer_other, time)
        }
    }
    OfferBanner(message, if (reading) "reader.offer" else "player.offer", accept, dismiss, modifier)
}

/** An offer to go to another place, with Go There and Stay Here. tag names the banner, and its buttons by suffix. */
@Composable
private fun OfferBanner(message: String, tag: String, accept: () -> Unit, dismiss: () -> Unit, modifier: Modifier) {
    Card(modifier.fillMaxWidth().testTag(tag)) {
        Row(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Icon(Lucide.Refresh, 18.dp, tint = Theme.primary)
            Text(message, Modifier.weight(1f), style = Type.subheadline)
            val goThere = text(R.string.go_there)
            Text(
                goThere,
                Modifier
                    .testTag("$tag.accept")
                    .clickable(role = Role.Button, onClick = accept)
                    .heightIn(min = 44.dp)
                    .padding(horizontal = 4.dp)
                    .wrapContentHeight(Alignment.CenterVertically),
                Theme.primary, style = Type.subheadline.semibold,
            )
            Control("$tag.dismiss", text(R.string.stay_here), dismiss, Modifier.size(44.dp)) { FixedIcon(Lucide.X, 16.dp, tint = Theme.mutedForeground) }
        }
    }
}

// The Book page

/**
 * Variant E's listen bar on a Book's page: the primary action for a Book
 * with an audiobook, with where the user is, the time left, and its fill as
 * far as the user is. It plays, and opens Now Playing.
 */
@Composable
fun ListenCard(progress: ListenProgress, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val model = LocalModel.current
    val player = model.session?.player
    val isThisFile = player?.file?.fileId == progress.fileId
    val playing = isThisFile && player?.showsPlaying == true
    val seconds = if (isThisFile) player.position else progress.seconds
    val rate = player?.rate(progress.fileId) ?: 1.0
    val fraction = if (progress.duration > 0) (seconds / progress.duration).coerceIn(0.0, 1.0) else 0.0
    val finished = progress.duration > 0 && seconds >= progress.duration - 1
    val title = text(
        when {
            playing -> R.string.listening
            finished -> R.string.listen_again
            seconds > 1 -> R.string.resume_listening
            else -> R.string.listen
        },
    )
    val whichFile = buildList {
        if (progress.audiobookCount > 1) {
            if (progress.fileName.isNotEmpty()) add(progress.fileName)
            if (progress.narrators.isNotEmpty()) add(text(R.string.narrated_by_names, progress.narrators.joinToString(", ")))
        }
    }
    val chapter = if ((seconds > 1 || playing) && !(finished && !playing)) {
        AudioChapters.index(seconds, progress.chapters)?.let { index -> AudioChapters.title(index, progress.chapters) ?: text(R.string.chapter_n, index + 1) }
    } else {
        null
    }
    val size = fileSize(progress.sizeBytes)
    val detail = when {
        finished && !playing -> text(R.string.finished)
        seconds <= 1 && !playing -> listOfNotNull(progress.duration.takeIf { it > 0 }?.let(Format::duration), size.takeIf { progress.sizeBytes > 0 }).joinToString(" · ")
        else -> text(R.string.time_left_at, Format.clock(PlaybackSpeed.timeLeft(seconds, progress.duration, rate)), PlaybackSpeed.label(rate))
    }
    val percent = Format.percent(fraction)
    val spoken = listOf(title) + whichFile + listOfNotNull(chapter) + listOf(if (seconds > 1) "$percent, $detail" else detail)
    ProgressCard(
        "book.listen", spoken.joinToString(", "), { model.listen(progress.fileId) }, modifier, enabled,
        fill = if (finished) 0.0 else fraction, title = title, lines = whichFile.map { it to 2 } + listOfNotNull(chapter?.let { it to 1 }),
        detail = detail, percent = percent.takeIf { seconds > 1 && !finished },
    ) {
        if (playing) PlayingIndicator(true, 14.dp, Theme.primaryForeground) else FixedIcon(if (finished) Lucide.RotateCcw else Lucide.Headphones, 22.dp, tint = Theme.primaryForeground)
    }
}

/**
 * Variant E's bars on a Book's page, the listen bar and the read bar: the
 * title, lines naming the File and the chapter (each with its most lines),
 * a detail line, how far through, and the card filled as far as fill. At
 * large text sizes the parts stack, so no word breaks.
 */
@Composable
fun ProgressCard(
    tag: String, spoken: String, onClick: () -> Unit, modifier: Modifier, enabled: Boolean, fill: Double, title: String,
    lines: List<Pair<String, Int>>, detail: String?, percent: String?, icon: @Composable () -> Unit,
) {
    val stacked = Theme.largeText
    Control(tag, spoken, onClick, modifier.fillMaxWidth(), enabled = enabled, scale = 0.98f, shape = RoundedCornerShape(14.dp)) {
        val shape = RoundedCornerShape(14.dp)
        Box(
            Modifier
                .fillMaxWidth()
                .shadow(14.dp, shape, ambientColor = Theme.primary, spotColor = Theme.primary)
                .clip(shape)
                // Opaque underneath, or the shadow shows through the card.
                .background(Theme.background)
                .background(Theme.primary.copy(alpha = 0.78f)),
        ) {
            // The card is its own progress bar, filled as far as the user is.
            Box(Modifier.matchParentSize()) {
                Box(Modifier.fillMaxHeight().fillMaxWidth(fill.toFloat().coerceIn(0f, 1f)).background(Theme.primary))
            }
            val content: @Composable () -> Unit = {
                Column(if (stacked) Modifier.fillMaxWidth() else Modifier, Arrangement.spacedBy(2.dp)) {
                    if (!stacked) Text(title, style = Type.callout.bold, color = Theme.primaryForeground)
                    lines.forEach { (line, most) ->
                        Text(line, color = Theme.primaryForeground, style = Type.caption.medium, maxLines = if (stacked) Int.MAX_VALUE else most, overflow = TextOverflow.Ellipsis)
                    }
                    detail?.let {
                        Text(it, Modifier.alpha(0.8f), Theme.primaryForeground, style = Type.caption, maxLines = if (stacked) Int.MAX_VALUE else 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            val iconSlot: @Composable () -> Unit = { Box(Modifier.width(24.dp), Alignment.Center) { icon() } }
            if (stacked) {
                Column(Modifier.fillMaxWidth().heightIn(min = 60.dp).padding(horizontal = 16.dp, vertical = 12.dp), Arrangement.spacedBy(6.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        iconSlot()
                        Text(title, style = Type.callout.bold, color = Theme.primaryForeground)
                    }
                    content()
                    percent?.let { Text(it, color = Theme.primaryForeground, style = Type.title3.copy(fontWeight = FontWeight.ExtraBold, letterSpacing = (-0.4).sp).tabular) }
                }
            } else {
                Row(Modifier.fillMaxWidth().heightIn(min = 60.dp).padding(horizontal = 16.dp, vertical = 12.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    iconSlot()
                    Box(Modifier.weight(1f)) { content() }
                    percent?.let { Text(it, color = Theme.primaryForeground, style = Type.title3.copy(fontWeight = FontWeight.ExtraBold, letterSpacing = (-0.4).sp).tabular) }
                }
            }
        }
    }
}

/**
 * A File's listen button beside its row on the Book's page: headphones, or
 * the playing indicator while it plays. available is whether it can play
 * now, which takes the server for one not downloaded.
 */
@Composable
fun FileListenButton(fileId: Long, label: String, available: Boolean, narrators: List<String> = emptyList()) {
    val model = LocalModel.current
    val player = model.session?.player
    val playing = player?.file?.fileId == fileId && player.showsPlaying
    // Names the narrators too, since editions often share a name.
    val spoken = if (narrators.isEmpty()) text(R.string.listen_to, label) else text(R.string.listen_to_narrated, label, narrators.joinToString(", "))
    Control(
        "file.listen.$fileId", spoken, { model.listen(fileId) }, Modifier.size(44.dp).needsConnection(available),
        enabled = available, shape = RoundedCornerShape(10.dp),
    ) {
        Box(Modifier.size(40.dp).background(Theme.primary.copy(alpha = 0.12f), RoundedCornerShape(10.dp)), Alignment.Center) {
            if (playing) PlayingIndicator(true, 14.dp) else FixedIcon(Lucide.Headphones, 18.dp, tint = Theme.primary)
        }
    }
}
