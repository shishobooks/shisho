package com.shishobooks.shisho.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.add
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalMinimumInteractiveComponentSize
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Installation

// Taps

/**
 * A tap target that gives a little under the finger, as the iOS app's do,
 * with Android's ripple. Its children are read as one. onLongClick, when
 * given, is what pressing and holding it does, such as opening its menu.
 */
@Composable
fun Modifier.pressable(
    label: String? = null, scale: Float = 0.97f, shape: Shape = Theme.shape, onLongClick: (() -> Unit)? = null, longClickLabel: String? = null,
    onClick: () -> Unit,
): Modifier {
    val interactions = remember { MutableInteractionSource() }
    val given = this.givesUnder(interactions, scale)
    if (onLongClick == null) return given.clickableIn(shape, interactions, label, onClick)
    return given.clip(shape).combinedClickable(
        interactions, ripple(), onClickLabel = label, role = Role.Button, onLongClickLabel = longClickLabel, onLongClick = onLongClick, onClick = onClick,
    )
}

/** Gives a little while interactions says it's pressed. */
@Composable
private fun Modifier.givesUnder(interactions: MutableInteractionSource, scale: Float): Modifier {
    val pressed by interactions.collectIsPressedAsState()
    val shown by animateFloatAsState(if (pressed) scale else 1f, label = "press")
    return this.graphicsLayer {
        scaleX = shown
        scaleY = shown
    }
}

internal fun Modifier.clickableIn(shape: Shape, interactions: MutableInteractionSource, label: String?, onClick: () -> Unit): Modifier =
    clip(shape).clickable(interactions, ripple(), onClickLabel = label, role = Role.Button, onClick = onClick)

/** Makes test tags Android resource ids, which the harness finds controls by. */
fun Modifier.testIds(): Modifier = semantics { testTagsAsResourceId = true }

// Cards

/** The web app's card: its background, a hairline border, and a soft shadow. */
@Composable
fun Card(modifier: Modifier = Modifier, shape: Shape = Theme.cardShape, onClick: (() -> Unit)? = null, content: @Composable ColumnScope.() -> Unit) {
    val border = BorderStroke(1.dp, Theme.border)
    if (onClick == null) {
        Surface(modifier, shape, Theme.card, Theme.foreground, shadowElevation = 1.dp, border = border) { Column(content = content) }
    } else {
        val interactions = remember { MutableInteractionSource() }
        Surface(
            onClick, modifier.givesUnder(interactions, 0.98f),
            shape = shape, color = Theme.card, contentColor = Theme.foreground, shadowElevation = 1.dp, border = border, interactionSource = interactions,
        ) { Column(content = content) }
    }
}

@Composable
fun Hairline(modifier: Modifier = Modifier) = HorizontalDivider(modifier, 1.dp, Theme.border)

// Badges

/**
 * A File Type, as the web app's secondary badge draws it: a rounded
 * rectangle, not a pill.
 */
@Composable
fun FileTypeChip(fileType: String, modifier: Modifier = Modifier, outlined: Boolean = false) {
    val shape = RoundedCornerShape(5.dp)
    val look = if (outlined) Modifier.border(1.dp, Theme.border, shape) else Modifier.background(Theme.secondary, shape)
    Text(
        FileTypes.label(fileType),
        modifier.then(look).padding(horizontal = 7.dp, vertical = 2.dp),
        color = Theme.foreground, style = Type.caption.medium, maxLines = 1, softWrap = false,
    )
}

/**
 * The web app's secondary badge: a count or label in a muted rounded
 * rectangle, such as "3 books".
 */
@Composable
fun CountBadge(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        modifier.background(Theme.secondary, RoundedCornerShape(6.dp)).padding(horizontal = 9.dp, vertical = 4.dp),
        color = Theme.foreground, style = Type.footnote.medium,
    )
}

/**
 * A Series Number in the primary color's square, as the web app badges it:
 * "3", or a range such as "1-6".
 */
@Composable
fun SeriesNumberBadge(range: String, modifier: Modifier = Modifier) {
    Box(
        modifier
            .background(Theme.primary, RoundedCornerShape(4.dp))
            .defaultMinSize(18.dp, 18.dp)
            .padding(horizontal = 5.dp, vertical = 1.dp)
            .clearAndSetSemantics {},
        Alignment.Center,
    ) {
        Text(range, color = Theme.primaryForeground, style = Type.caption.bold.tabular)
    }
}

// Buttons

/**
 * What TalkBack says of a control that needs the server while the app can't
 * reach it, as the iOS app's NeedsConnection hints it, or null when it can.
 * The control dims and stops taking taps itself; the strip above the tabs
 * says why.
 */
@Composable
fun needsConnectionWords(available: Boolean): String? = if (available) null else text(R.string.needs_connection)

/**
 * Says [needsConnectionWords] on the control this modifies, as its state.
 * Put it outside the control's own semantics, which it joins, and only on a
 * control that sets no state of its own.
 */
@Composable
fun Modifier.needsConnection(available: Boolean): Modifier {
    val words = needsConnectionWords(available) ?: return this
    return semantics { stateDescription = words }
}

/** The primary button: full width, the primary color. */
@Composable
fun PrimaryButton(onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, content: @Composable () -> Unit) {
    val interactions = remember { MutableInteractionSource() }
    Surface(
        onClick, modifier.fillMaxWidth().givesUnder(interactions, 0.98f),
        enabled = enabled, shape = Theme.controlShape,
        color = Theme.primary.copy(alpha = if (enabled) 1f else 0.45f), contentColor = Theme.primaryForeground, interactionSource = interactions,
    ) {
        Box(Modifier.heightIn(min = 50.dp).padding(horizontal = 16.dp, vertical = 8.dp), Alignment.Center) {
            CompositionLocalProvider(LocalTextStyle provides Type.headline.semibold, content = content)
        }
    }
}

/**
 * A labeled text field in the web app's input style, with an icon, around a
 * Compose field. Sign-in's fields are its own, on native views for autofill.
 */
@Composable
fun LabeledInput(label: String, icon: Lucide, focused: Boolean, field: @Composable () -> Unit) {
    val outline by animateColorAsState(if (focused) Theme.primary else Theme.input, label = "outline")
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        // The field says its own name.
        Text(label, Modifier.clearAndSetSemantics {}, style = Type.subheadline.medium)
        Row(
            Modifier
                .fillMaxWidth()
                .heightIn(min = 50.dp)
                .background(Theme.card, Theme.controlShape)
                .border(if (focused) 1.5.dp else 1.dp, outline, Theme.controlShape)
                .padding(horizontal = 14.dp, vertical = 8.dp),
            Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
        ) {
            Icon(icon, 18.dp, tint = if (focused) Theme.primary else Theme.mutedForeground)
            Box(Modifier.weight(1f)) { field() }
        }
    }
}

/** The outlined button, full width, for secondary actions. */
@Composable
fun OutlineButton(
    label: String, icon: Lucide, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, destructive: Boolean = false,
    description: String? = null,
    // Narrower padding, for a button whose label would otherwise break in a row of three.
    compact: Boolean = false,
) {
    Surface(
        onClick, modifier.fillMaxWidth().then(if (description != null) Modifier.semantics { contentDescription = description } else Modifier), enabled = enabled, shape = Theme.controlShape, color = Theme.card,
        contentColor = (if (destructive) Theme.destructive else Theme.foreground).copy(alpha = if (enabled) 1f else 0.45f),
        border = BorderStroke(1.dp, Theme.border),
    ) {
        Row(
            Modifier.heightIn(min = 48.dp).padding(horizontal = if (compact) 8.dp else 16.dp, vertical = 8.dp)
                .then(if (description != null) Modifier.clearAndSetSemantics {} else Modifier),
            Arrangement.spacedBy(if (compact) 6.dp else 8.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
        ) {
            Icon(icon, 19.dp)
            Text(label, style = Type.headline.medium)
        }
    }
}

/**
 * The web app's small outlined button (`Button variant="outline"
 * size="sm"`), for choosing and browsing.
 */
@Composable
fun SmallOutlineButton(onClick: () -> Unit, modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Compact {
        Surface(
            onClick, modifier, shape = Theme.shape, color = Theme.card, contentColor = Theme.foreground, border = BorderStroke(1.dp, Theme.border),
        ) {
            Row(
                Modifier.heightIn(min = 36.dp).padding(horizontal = 12.dp, vertical = 6.dp),
                Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
            ) {
                CompositionLocalProvider(LocalTextStyle provides Type.footnote.medium) { content() }
            }
        }
    }
}

/**
 * The small primary button, for a sheet's Done. busy turns its words into a
 * spinner, the same size, while what it started runs.
 */
@Composable
fun SmallPrimaryButton(label: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, busy: Boolean = false) {
    Compact {
        Surface(
            onClick, modifier, enabled = enabled && !busy, shape = Theme.shape,
            color = Theme.primary.copy(alpha = if (enabled || busy) 1f else 0.45f), contentColor = Theme.primaryForeground,
        ) {
            Box(Modifier.heightIn(min = 36.dp).padding(horizontal = 14.dp, vertical = 6.dp), Alignment.Center) {
                // Laid out and read still, so the button keeps its width and name.
                Text(label, Modifier.alpha(if (busy) 0f else 1f), style = Type.footnote.semibold)
                if (busy) CircularProgressIndicator(Modifier.size(16.dp), color = Theme.primaryForeground, strokeWidth = 2.dp)
            }
        }
    }
}

/**
 * Lays its controls out at their own size. They still answer to touches
 * around them, as far as Android asks, without spacing themselves out for it.
 */
@Composable
private fun Compact(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalMinimumInteractiveComponentSize provides Dp.Unspecified, content = content)
}

/** A button that's only its words, in the primary color or muted. */
@Composable
fun TextLink(
    label: String, onClick: () -> Unit, modifier: Modifier = Modifier, style: TextStyle = Type.subheadline.semibold, color: Color = Theme.primary,
    spoken: String? = null,
) {
    Text(
        label,
        modifier
            .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null, onClick)
            .heightIn(min = 44.dp)
            .padding(horizontal = 4.dp)
            .then(if (spoken == null) Modifier else Modifier.semantics { contentDescription = spoken })
            .wrapContentHeight(Alignment.CenterVertically),
        color = color, style = style,
    )
}

/** Room above a bar, so it isn't tight under a short status bar, as a Galaxy's is. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun topBarInsets(): WindowInsets = TopAppBarDefaults.windowInsets.add(WindowInsets(top = 8.dp))

/** An icon in a bar, with the target Android asks for. */
@Composable
fun BarButton(icon: Lucide, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    IconButton(onClick, modifier, enabled = enabled) {
        Box(Modifier.semantics { contentDescription = label }) { FixedIcon(icon, 22.dp) }
    }
}

/** Opens a web page in the browser, or does nothing on a device without one. */
@Composable
fun webOpener(): (String) -> Unit {
    val uris = LocalUriHandler.current
    return { url ->
        try {
            uris.openUri(url)
        } catch (_: IllegalArgumentException) {
        }
    }
}

/** Opens where the app is updated, for a server too new for this version. */
@Composable
fun UpdateAppLink() {
    val open = webOpener()
    Row(
        Modifier
            .testTag("update.link")
            .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null) { open(Installation.UPDATE_URL) }
            .heightIn(min = 44.dp),
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        Icon(Lucide.ArrowUpRight, 18.dp, tint = Theme.primary)
        Text(text(R.string.update_app), color = Theme.primary, style = Type.subheadline.semibold)
    }
}

// Notices

/** How far a NoticeCard's action reaches into the card's padding. */
private val NOTICE_ACTION_OVERHANG = 12.dp

/** A notice above content: an icon, text, and an optional action. */
@Composable
fun NoticeCard(
    text: String, icon: Lucide, modifier: Modifier = Modifier, tint: Color = Theme.mutedForeground,
    action: (@Composable () -> Unit)? = null,
) {
    Card(modifier.fillMaxWidth()) {
        Row(Modifier.padding(14.dp), Arrangement.spacedBy(12.dp)) {
            Icon(icon, 19.dp, Modifier.padding(top = 1.dp), tint)
            Column {
                Text(text, style = Type.subheadline)
                // The action's tap target is 44 tall, with room over and
                // under its label; the room under reaches into the card's
                // padding, so the card has as much space under the label as
                // over its text. iOS's noticeAction does the same.
                if (action != null) {
                    Box(
                        Modifier.layout { measurable, constraints ->
                            val placeable = measurable.measure(constraints)
                            val overhang = minOf(NOTICE_ACTION_OVERHANG.roundToPx(), placeable.height)
                            layout(placeable.width, placeable.height - overhang) { placeable.place(0, 0) }
                        },
                    ) { action() }
                }
            }
        }
    }
}

/** Says a screen has nothing to show yet. */
@Composable
fun EmptyNotice(title: String, icon: Lucide, modifier: Modifier = Modifier, message: String? = null, iconSize: Dp = 40.dp) {
    Column(
        modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.padding(horizontal = 32.dp, vertical = 56.dp),
        Arrangement.spacedBy(10.dp), Alignment.CenterHorizontally,
    ) {
        FixedIcon(icon, iconSize, Modifier.padding(bottom = 4.dp), Theme.primary)
        Text(title, style = Type.headline.semibold, textAlign = TextAlign.Center)
        if (message != null) Text(message, color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
    }
}

/**
 * An empty screen while a sync runs, as just after signing in, so it doesn't
 * read as having nothing in it.
 */
@Composable
fun SyncingNotice(modifier: Modifier = Modifier) {
    Column(
        modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.padding(horizontal = 32.dp, vertical = 56.dp),
        Arrangement.spacedBy(14.dp), Alignment.CenterHorizontally,
    ) {
        CircularProgressIndicator(Modifier.size(36.dp), color = Theme.primary)
        Text(text(R.string.downloading_library_wait), color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
    }
}

// Headings

/** A screen's heading over its content, with a count beside it. */
@Composable
fun SectionHeading(title: String, modifier: Modifier = Modifier, count: String? = null) {
    Row(modifier.fillMaxWidth().padding(top = 20.dp, bottom = 12.dp), Arrangement.spacedBy(8.dp), Alignment.Bottom) {
        Text(title, Modifier.weight(1f).semantics { heading() }, style = Type.title3.semibold)
        if (count != null) Text(count, color = Theme.mutedForeground, style = Type.subheadline)
    }
}

/** A tab's own heading at the top of its first screen. */
@Composable
fun TabHeading(title: String, modifier: Modifier = Modifier) {
    Text(title, modifier.semantics { heading() }, style = Type.title2.semibold)
}

// Progress

/** How far through something is, as a thin bar. */
@Composable
fun ProgressBar(value: Float, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(2.dp)
    Box(modifier.height(4.dp).fillMaxWidth().background(Theme.primary.copy(alpha = 0.2f), shape)) {
        Box(Modifier.fillMaxWidth(value.coerceIn(0f, 1f)).height(4.dp).background(Theme.primary, shape))
    }
}

// Settings

/**
 * A setting that's on or off: its name beside its switch, with what it does
 * in smaller text under the name, when it needs saying. The whole row is
 * the control. An emphasized description stands out, as when it says why
 * something waits. horizontal is the room each side, inside the row.
 *
 * Its press highlight keeps at least [ToggleHighlightInset] clear of the
 * words and the switch: a row whose own room is less, as one set straight
 * in a sheet's margins, draws the highlight out into those margins, rounded,
 * while the words stay where the room puts them.
 */
@Composable
fun SettingToggle(
    title: String, description: String?, on: Boolean, onChange: (Boolean) -> Unit, tag: String, emphasized: Boolean = false, horizontal: Dp = 16.dp,
) {
    val outset = (ToggleHighlightInset - horizontal).coerceAtLeast(0.dp)
    Row(
        Modifier
            .testTag(tag)
            .then(if (outset > 0.dp) Modifier.bleed(outset).clip(Theme.shape) else Modifier)
            .toggleable(on, role = Role.Switch, onValueChange = onChange)
            .fillMaxWidth()
            .padding(horizontal = horizontal + outset, vertical = 10.dp)
            .heightIn(min = 44.dp),
        Arrangement.spacedBy(16.dp), Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
            Text(title, style = Type.subheadline.medium)
            description?.let { Text(it, color = if (emphasized) Theme.foreground else Theme.mutedForeground, style = Type.footnote) }
        }
        // Drawn only; the row is the control.
        Switch(
            on, onCheckedChange = null,
            colors = SwitchDefaults.colors(
                checkedTrackColor = Theme.primary, checkedThumbColor = Theme.primaryForeground,
                uncheckedTrackColor = Theme.muted, uncheckedThumbColor = Theme.mutedForeground, uncheckedBorderColor = Theme.mutedForeground,
            ),
        )
    }
}

/** The least room a toggle's press highlight keeps each side of its words and switch. */
private val ToggleHighlightInset = 12.dp

/**
 * Lays out what follows margin wider each side than the slot it's given,
 * reaching into the margins around it, while taking up only the slot.
 */
fun Modifier.bleed(margin: Dp): Modifier = layout { measurable, constraints ->
    val extra = margin.roundToPx() * 2
    val placeable = measurable.measure(constraints.copy(minWidth = 0, maxWidth = constraints.maxWidth + extra))
    layout(constraints.maxWidth, placeable.height) { placeable.place(-extra / 2, 0) }
}

/**
 * A row of a card: an icon's or avatar's place, words, and what's at its end.
 * onLongClick, when given, is what pressing and holding it does, such as
 * opening its menu.
 */
@Composable
fun CardRow(
    onClick: () -> Unit, modifier: Modifier = Modifier, label: String? = null, minHeight: Dp = 56.dp,
    onLongClick: (() -> Unit)? = null, longClickLabel: String? = null, content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier
            .then(
                if (onLongClick == null) {
                    Modifier.clickable(onClickLabel = label, role = Role.Button, onClick = onClick)
                } else {
                    Modifier.combinedClickable(
                        onClickLabel = label, role = Role.Button, onLongClickLabel = longClickLabel, onLongClick = onLongClick, onClick = onClick,
                    )
                },
            )
            .fillMaxWidth()
            .heightIn(min = minHeight)
            .padding(horizontal = 16.dp, vertical = 8.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically, content,
    )
}

/**
 * The first of options that fits the width it's given, at its natural
 * width, or else the last, as SwiftUI's ViewThatFits picks: a label's words
 * where there's room, and less of them where there isn't. Each option is one
 * thing; the last is cut if even it doesn't fit.
 */
@Composable
fun FirstThatFits(vararg options: @Composable () -> Unit, modifier: Modifier = Modifier) {
    Layout(options.toList(), modifier) { groups, constraints ->
        val chosen = groups.indexOfFirst { group -> group.sumOf { it.maxIntrinsicWidth(Constraints.Infinity) } <= constraints.maxWidth }
            .takeIf { it >= 0 } ?: groups.lastIndex
        val placeables = groups[chosen].map { it.measure(constraints.copy(minWidth = 0)) }
        layout(placeables.maxOfOrNull { it.width } ?: 0, placeables.maxOfOrNull { it.height } ?: 0) {
            placeables.forEach { it.placeRelative(0, 0) }
        }
    }
}

/** One line of a name, cut at its end. */
@Composable
fun OneLine(text: String, modifier: Modifier = Modifier, color: Color = LocalContentColor.current, style: TextStyle = LocalTextStyle.current) {
    Text(text, modifier, color, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

/**
 * Asks before something that can't be taken back, with what happens when
 * there's more to say. tag is the confirm button's id, shared with iOS, and
 * cancelTag Cancel's, where iOS names it otherwise, and cancelLabel its words.
 */
@Composable
fun ConfirmDialog(
    title: String, action: String, tag: String, dismiss: () -> Unit, message: String? = null, cancelTag: String = "$tag.cancel",
    cancelLabel: String = text(R.string.cancel), confirm: () -> Unit,
) {
    AlertDialog(
        dismiss,
        modifier = Modifier.testIds(),
        title = { Text(title, style = Type.title3.semibold) },
        text = message?.let { { Text(it, style = Type.subheadline, color = Theme.mutedForeground) } },
        confirmButton = { TextButton(confirm, Modifier.testTag(tag)) { Text(action, color = Theme.destructive, style = Type.subheadline.semibold) } },
        dismissButton = { TextButton(dismiss, Modifier.testTag(cancelTag)) { Text(cancelLabel, color = Theme.foreground, style = Type.subheadline.medium) } },
        shape = Theme.cardShape, containerColor = Theme.card, titleContentColor = Theme.foreground, tonalElevation = 0.dp,
    )
}
