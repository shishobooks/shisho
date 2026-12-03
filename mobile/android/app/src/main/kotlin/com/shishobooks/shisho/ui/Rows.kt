package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.ResourceSummary
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.TagScope

/**
 * A Person, Genre, Tag, or Publisher in a list, as the web app's resource
 * lists show one: its covers, its name over its sort name or parent and
 * other names, and its counts. A namespaced Tag says its namespace over its
 * name, except where a list already shows only that namespace's; a Publisher
 * names its parent first, except on the parent's own page.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ResourceRow(item: ResourceSummary, kind: ResourceKind, tag: String, showsNamespace: Boolean = true, showsParent: Boolean = true) {
    val model = LocalModel.current
    val namespace = item.namespace.takeIf { showsNamespace }
    val parent = item.parentName.takeIf { showsParent }
    val detail = listOfNotNull(parent, item.detail.takeIf(String::isNotEmpty)).joinToString(", ")
    val badges = badges(item, kind)
    val spoken = (listOfNotNull(namespace, item.shownName, parent?.let { text(R.string.part_of, it) }) + badges).joinToString(", ")
    // At large text sizes the counts go under the name, which keeps the
    // row's width.
    val stacked = Theme.largeText
    val open = { model.push(Route.Resource(kind, item.id, item.name)) }
    Card(
        // Cleared on the card itself, so the one node holds both its id and
        // its words: with children, Compose gives the words a node of their own.
        Modifier.testTag(tag).fillMaxWidth().clearAndSetSemantics {
            contentDescription = spoken
            role = Role.Button
            onClick {
                open()
                true
            }
        },
        Theme.rowShape, onClick = open,
    ) {
        Row(Modifier.padding(12.dp), Arrangement.spacedBy(12.dp), if (stacked) Alignment.Top else Alignment.CenterVertically) {
            PreviewStack(item.previews)
            Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                if (namespace != null) OneLine(namespace, color = Theme.mutedForeground, style = Type.caption2.semibold)
                Text(item.shownName, style = Type.headline.semibold, maxLines = if (stacked) 4 else 2, overflow = TextOverflow.Ellipsis)
                if (detail.isNotEmpty()) Text(detail, color = Theme.mutedForeground, style = Type.footnote, maxLines = if (stacked) 3 else 1, overflow = TextOverflow.Ellipsis)
                if (stacked) {
                    FlowRow(Modifier.padding(top = 6.dp), Arrangement.spacedBy(6.dp), Arrangement.spacedBy(6.dp)) { badges.forEach { CountBadge(it) } }
                }
            }
            if (!stacked) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp), horizontalAlignment = Alignment.End) { badges.forEach { CountBadge(it) } }
            }
        }
    }
}

@Composable
private fun badges(item: ResourceSummary, kind: ResourceKind): List<String> = when (kind) {
    // Files, as the web counts a publisher, since it belongs to a File.
    ResourceKind.Publisher -> listOfNotNull(
        countOf(R.plurals.files, item.fileCount),
        if (item.subPublisherFileCount > 0) countOf(R.plurals.sub_files, item.subPublisherFileCount) else null,
        if (item.subPublisherCount > 0) countOf(R.plurals.sub_publishers, item.subPublisherCount) else null,
    )
    ResourceKind.Person -> listOfNotNull(
        if (item.authoredCount > 0) countOf(R.plurals.books_authored, item.authoredCount) else null,
        if (item.narratedCount > 0) countOf(R.plurals.files_narrated, item.narratedCount) else null,
    )
    else -> listOf(booksCount(item.bookCount))
}

// Tags

/** A tab of [TagScopeTabs], with how many tags it holds, or null. */
data class ScopeTab(val scope: TagScope, val label: String, val count: Int? = null)

/**
 * Tabs over a list of tags in a Library with tag namespaces, as the web
 * shows them: the plain tags, each namespace, and in a picker, every tag.
 */
@Composable
fun TagScopeTabs(tabs: List<ScopeTab>, scope: TagScope, modifier: Modifier = Modifier, pick: (TagScope) -> Unit) {
    Row(modifier.horizontalScroll(rememberScrollState()).padding(horizontal = PageMargin), Arrangement.spacedBy(8.dp)) {
        tabs.forEach { tab ->
            val on = tab.scope == scope
            val spoken = tab.count?.let { text(R.string.tab_count, tab.label, countOf(R.plurals.tags, it)) } ?: tab.label
            val color = if (on) Theme.primaryForeground else Theme.foreground
            Row(
                Modifier
                    .testTag(
                        when (tab.scope) {
                            TagScope.All -> "tags.scope.all"
                            TagScope.Plain -> "tags.scope.plain"
                            is TagScope.Namespace -> "tags.scope.${tab.scope.name}"
                        },
                    )
                    .clip(CircleShape)
                    .background(if (on) Theme.primary else Theme.secondary)
                    .selectable(on, role = Role.Tab) { pick(tab.scope) }
                    .semantics { contentDescription = spoken }
                    .heightIn(min = 40.dp)
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
            ) {
                Text(tab.label, Modifier.clearAndSetSemantics {}, color, style = Type.subheadline.medium, maxLines = 1)
                if (tab.count != null) Text(tab.count.toString(), Modifier.clearAndSetSemantics {}, color.copy(alpha = 0.7f), style = Type.caption.tabular)
            }
        }
    }
}

// Search

/** A field to search or narrow a list with. */
@Composable
fun SearchField(value: String, onChange: (String) -> Unit, prompt: String, modifier: Modifier = Modifier, tag: String = "search.field") {
    val focus = LocalFocusManager.current
    BasicTextField(
        value, onChange, modifier.testTag(tag).fillMaxWidth(),
        singleLine = true, textStyle = Type.body.copy(color = Theme.foreground), cursorBrush = SolidColor(Theme.primary),
        keyboardOptions = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, KeyboardType.Text, ImeAction.Search),
        keyboardActions = KeyboardActions { focus.clearFocus() },
    ) { field ->
        Row(
            Modifier.heightIn(min = 44.dp).background(Theme.muted, Theme.controlShape).border(1.dp, Theme.border, Theme.controlShape).padding(start = 12.dp, end = 4.dp),
            Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
        ) {
            Icon(Lucide.Search, 18.dp, tint = Theme.mutedForeground)
            Box(Modifier.weight(1f)) {
                if (value.isEmpty()) OneLine(prompt, color = Theme.mutedForeground, style = Type.body)
                field()
            }
            if (value.isNotEmpty()) BarButton(Lucide.X, text(R.string.clear_search), { onChange("") }, Modifier.testTag("$tag.clear"))
        }
    }
}

// Text

/** Text cut to a few lines with a Show more button, which shows only when the text doesn't fit. */
@Composable
fun ExpandableText(text: String, tag: String, modifier: Modifier = Modifier, lines: Int = 5, style: TextStyle = Type.subheadline) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    var cut by remember(text) { mutableStateOf(false) }
    Column(modifier) {
        Text(
            text, Modifier.testTag(tag), style = style, maxLines = if (expanded) Int.MAX_VALUE else lines, overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!expanded) cut = it.hasVisualOverflow },
        )
        if (cut || expanded) {
            TextLink(text(if (expanded) R.string.show_less else R.string.show_more), { expanded = !expanded }, Modifier.testTag("$tag.more"))
        }
    }
}

/**
 * Names that link to their pages in running text, separated by commas, as
 * the web app's bylines and lists of links do.
 */
@Composable
fun linkedText(content: LinkedText.() -> Unit): AnnotatedString {
    val model = LocalModel.current
    val builder = LinkedText(Theme.foreground, Theme.mutedForeground) { model.push(it) }
    builder.content()
    return builder.builder.toAnnotatedString()
}

class LinkedText(private val color: Color, private val mutedColor: Color, private val open: (Route) -> Unit) {
    internal val builder = AnnotatedString.Builder()

    /** Text between the links. */
    fun muted(text: String) {
        builder.pushStyle(SpanStyle(mutedColor))
        builder.append(text)
        builder.pop()
    }

    /** A linked name, underlined as the web's text links are. */
    fun link(text: String, route: Route, open: (Route) -> Unit = this.open) {
        val styles = TextLinkStyles(SpanStyle(color, textDecoration = TextDecoration.Underline))
        builder.withLink(LinkAnnotation.Clickable(route.toString(), styles) { open(route) }) { append(text) }
    }

    /** A link that acts on the page rather than opening one, in color, as "+2 more" does. */
    fun action(text: String, color: Color, act: () -> Unit) {
        builder.withLink(LinkAnnotation.Clickable(text, TextLinkStyles(SpanStyle(color))) { act() }) { append(text) }
    }

        fun links(items: List<Pair<Route, String>>, open: (Route) -> Unit = this.open) = items.forEachIndexed { index, (route, name) ->
        if (index > 0) muted(", ")
        link(name, route, open)
    }
}

/** Labels and their values side by side, or the label over its value at large text sizes. */
@Composable
fun LabeledRow(label: String, labelWidth: Dp, modifier: Modifier = Modifier, value: @Composable () -> Unit) {
    // Capitals only on screen; TalkBack reads the word.
    val name: @Composable (Modifier) -> Unit = { look ->
        Text(
            label.uppercase(), look.clearAndSetSemantics { contentDescription = label }, Theme.mutedForeground,
            style = Type.caption.semibold.copy(letterSpacing = 0.8.sp),
        )
    }
    if (Theme.largeText) {
        Column(modifier, Arrangement.spacedBy(4.dp)) {
            name(Modifier)
            value()
        }
    } else {
        Row(modifier, Arrangement.spacedBy(12.dp)) {
            name(Modifier.alignByBaseline().width(labelWidth))
            Box(Modifier.weight(1f).alignByBaseline()) { value() }
        }
    }
}
