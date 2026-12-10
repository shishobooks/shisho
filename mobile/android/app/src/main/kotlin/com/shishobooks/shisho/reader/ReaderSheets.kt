package com.shishobooks.shisho.reader

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsBottomHeight
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BundledFont
import com.shishobooks.shisho.core.ChapterListScroll
import com.shishobooks.shisho.core.FontImportError
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ReaderFont
import com.shishobooks.shisho.core.ReaderFonts
import com.shishobooks.shisho.core.ReaderSearch
import com.shishobooks.shisho.core.ReaderSettings
import com.shishobooks.shisho.ui.Control
import com.shishobooks.shisho.ui.FixedIcon
import com.shishobooks.shisho.ui.Icon
import com.shishobooks.shisho.ui.Lucide
import com.shishobooks.shisho.ui.OutlineButton
import com.shishobooks.shisho.ui.SettingToggle
import com.shishobooks.shisho.ui.Sheet
import com.shishobooks.shisho.ui.Theme
import com.shishobooks.shisho.ui.Type
import com.shishobooks.shisho.ui.medium
import com.shishobooks.shisho.ui.resources
import com.shishobooks.shisho.ui.scrollsInPlace
import com.shishobooks.shisho.ui.semibold
import com.shishobooks.shisho.ui.sheetBelow
import com.shishobooks.shisho.ui.tabular
import com.shishobooks.shisho.ui.text
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.IOException

/**
 * A sheet over the reader in the app's colors, headed as iOS's sheets are:
 * the title in the middle, Done on the right, and Back on the left in a
 * page within it. partial opens it at half height first, so the page shows
 * each change beside it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ReaderSheetFrame(
    title: String, doneTag: String, close: () -> Unit, partial: Boolean = false, back: (() -> Unit)? = null,
    content: @Composable ColumnScope.(close: () -> Unit) -> Unit,
) {
    // Named: Sheet's second Boolean is unsaved, which would ask before
    // each swipe away, though the settings apply as they change.
    Sheet(close, partial = partial) { hide ->
        Box(Modifier.fillMaxWidth().padding(horizontal = 8.dp).heightIn(min = 44.dp)) {
            if (back != null) {
                Control("reader.sheet.back", text(R.string.back), back, Modifier.align(Alignment.CenterStart).size(44.dp)) {
                    FixedIcon(Lucide.ChevronLeft, 24.dp, tint = Theme.primary)
                }
            }
            Text(title, Modifier.align(Alignment.Center).semantics { heading() }, style = Type.subheadline.semibold)
            val done = text(R.string.done)
            Text(
                done,
                Modifier
                    .align(Alignment.CenterEnd)
                    .testTag(doneTag)
                    .clickable(role = Role.Button, onClick = hide)
                    .heightIn(min = 44.dp)
                    .padding(horizontal = 12.dp, vertical = 12.dp),
                Theme.primary, style = Type.subheadline.semibold,
            )
        }
        content(hide)
    }
}

// Contents

/** The table of contents, the chapter the reader is in marked and in view, each with how far through the book it starts. */
@Composable
fun ContentsSheet(entries: List<ContentsEntry>, currentId: Int?, close: () -> Unit, select: (ContentsEntry) -> Unit) {
    ReaderSheetFrame(text(R.string.reader_contents), "reader.contents.done", close, partial = true) {
        val list = rememberLazyListState()
        LaunchedEffect(Unit) {
            val index = entries.indexOfFirst { it.id == currentId }
            if (index > 0) list.scrollToItem(ChapterListScroll.firstRow(showing = index))
        }
        val untitled = text(R.string.reader_untitled)
        val selectedWord = text(R.string.selected_state)
        LazyColumn(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp)
                .border(1.dp, Theme.border, Theme.shape)
                .scrollsInPlace(list, growsFromTop = true),
            list,
        ) {
            itemsIndexed(entries, key = { _, entry -> entry.id }) { index, entry ->
                if (index > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.border))
                val current = entry.id == currentId
                val title = entry.title.ifEmpty { untitled }
                val percent = entry.position?.let(Format::percent)
                val enabled = entry.target != null
                Row(
                    Modifier
                        .fillMaxWidth()
                        .testTag("reader.contents.entry")
                        .background(if (current) Theme.primary.copy(alpha = 0.1f) else Color.Transparent)
                        // One node, found by its title, with how far in as its
                        // state; one the reader hasn't found yet can't be chosen.
                        // A button, as iOS's is: Android takes the tap away from
                        // a selected tab, and this one goes back to the chapter's
                        // start. Selected is said in the state, which ours replaces.
                        .clearAndSetSemantics {
                            contentDescription = title
                            listOfNotNull(selectedWord.takeIf { current }, percent).takeIf { it.isNotEmpty() }?.let {
                                stateDescription = it.joinToString(", ")
                            }
                            role = Role.Button
                            if (current) selected = true
                            if (enabled) onClick { select(entry); true } else disabled()
                        }
                        .clickable(enabled = enabled) { select(entry) }
                        .heightIn(min = 44.dp)
                        .padding(start = 12.dp + 16.dp * minOf(entry.depth, 4), end = 12.dp, top = 11.dp, bottom = 11.dp),
                    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
                ) {
                    Text(
                        title,
                        Modifier.weight(1f),
                        when {
                            !enabled -> Theme.mutedForeground
                            current -> Theme.primary
                            else -> Theme.foreground
                        },
                        style = Type.subheadline.medium,
                    )
                    percent?.let { Text(it, color = if (current) Theme.primary else Theme.mutedForeground, style = Type.caption.tabular) }
                }
            }
            item(contentType = "below") { Box(Modifier.fillMaxWidth().sheetBelow()) }
        }
    }
}

// Settings

/** The display settings, the web reader's list with its names and steps. Each change applies to the page at once and keeps the place. */
@Composable
fun ReaderSettingsSheet(model: ReaderModel, close: () -> Unit) {
    var fonts by remember { mutableStateOf(false) }
    ReaderSheetFrame(
        text(if (fonts) R.string.reader_font else R.string.reader_settings), "reader.settings.done", close, partial = true,
        back = if (fonts) ({ fonts = false }) else null,
    ) {
        androidx.activity.compose.BackHandler(enabled = fonts) { fonts = false }
        if (fonts) ReaderFontList(model) else SettingsList(model) { fonts = true }
    }
}

@Composable
private fun SettingsList(model: ReaderModel, openFonts: () -> Unit) {
    val settings = model.settings
    val change = model::changeSettings
    val scroll = rememberScrollState()
    Column(
        Modifier.scrollsInPlace(scroll).verticalScroll(scroll).sheetBelow().padding(horizontal = 20.dp).padding(top = 8.dp, bottom = 24.dp).widthIn(max = 560.dp),
        Arrangement.spacedBy(22.dp),
    ) {
        FontRow(model, openFonts)
        NumberSetting(ReaderSettings.Numeric.Size, settings.size) { value -> change { it.with(ReaderSettings.Numeric.Size, value) } }
        SettingToggle(
            text(R.string.reader_force_font_size), text(R.string.reader_force_font_size_detail), settings.forceFontSize,
            { on -> change { it.copy(forceFontSize = on) } }, "reader.forceFontSize", horizontal = 0.dp,
        )
        for (numeric in listOf(ReaderSettings.Numeric.LineSpacing, ReaderSettings.Numeric.HorizontalMargin, ReaderSettings.Numeric.VerticalMargin)) {
            NumberSetting(numeric, settings[numeric]) { value -> change { it.with(numeric, value) } }
        }
        SettingToggle(text(R.string.reader_justify), null, settings.justify, { on -> change { it.copy(justify = on) } }, "reader.justify", horizontal = 0.dp)
        ChoiceSet(
            text(R.string.reader_theme), ReaderSettings.ThemeChoice.entries, settings.themeChoice, { it.raw }, { themeLabel(it) }, "reader.theme",
        ) { choice -> change { it.copy(themeChoice = choice) } }
        ChoiceSet(
            text(R.string.reader_layout), ReaderSettings.Layout.entries, settings.layout, { it.raw },
            { text(if (it == ReaderSettings.Layout.Paginated) R.string.reader_layout_paginated else R.string.reader_layout_scrolled) }, "reader.layout",
        ) { layout -> change { it.copy(layout = layout) } }
        ChoiceSet(
            text(R.string.reader_pages), ReaderSettings.Pages.entries, settings.pages, { it.raw },
            { text(if (it == ReaderSettings.Pages.Auto) R.string.reader_pages_auto else R.string.reader_pages_one) }, "reader.pages",
            disabledReason = if (settings.layout == ReaderSettings.Layout.Scrolled) text(R.string.reader_only_paginated) else null,
            hint = text(R.string.reader_pages_hint),
        ) { pages -> change { it.copy(pages = pages) } }
    }
}

@Composable
private fun themeLabel(choice: ReaderSettings.ThemeChoice): String = text(
    when (choice) {
        ReaderSettings.ThemeChoice.System -> R.string.reader_theme_system
        ReaderSettings.ThemeChoice.Light -> R.string.reader_theme_light
        ReaderSettings.ThemeChoice.Sepia -> R.string.reader_theme_sepia
        ReaderSettings.ThemeChoice.Dark -> R.string.reader_theme_dark
        ReaderSettings.ThemeChoice.Black -> R.string.reader_theme_black
    },
)

/** The chosen font, which opens the list of fonts. */
@Composable
private fun FontRow(model: ReaderModel, open: () -> Unit) {
    val imported by model.fontStore.fonts.collectAsState()
    val name = ReaderFonts.name(model.settings.font, imported) ?: text(R.string.reader_books_font)
    val label = text(R.string.reader_font)
    Row(
        Modifier
            .fillMaxWidth()
            .testTag("reader.font")
            .clearAndSetSemantics {
                contentDescription = "$label, $name"
                role = Role.Button
                onClick { open(); true }
            }
            .border(1.dp, Theme.border, Theme.shape)
            .clickable(onClick = open)
            .heightIn(min = 44.dp)
            .padding(horizontal = 12.dp),
        Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
    ) {
        Text(label, Modifier.weight(1f), style = Type.subheadline.medium)
        Text(name, Modifier.testTag("reader.font.value"), Theme.mutedForeground, style = Type.subheadline, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
    }
}

/**
 * A setting set by number: a slider for big moves and minus and plus for
 * one step, with the value shown. The value follows a drag, and the book
 * reflows only when it ends.
 */
@Composable
private fun NumberSetting(setting: ReaderSettings.Numeric, value: Double, set: (Double) -> Unit) {
    var draft by remember { mutableStateOf<Double?>(null) }
    val shown = draft ?: value
    val label = numericLabel(setting)
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(2.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(label, Modifier.weight(1f).clearAndSetSemantics {}, style = Type.subheadline.medium)
            Text(setting.text(shown), Modifier.testTag("reader.${setting.identifier}.value"), Theme.mutedForeground, style = Type.subheadline.tabular)
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Step(setting, value, -1, set) { draft = null }
            val steps = ((setting.range.endInclusive - setting.range.start) / setting.step).toInt() - 1
            Slider(
                shown.toFloat(), { draft = setting.snapped(it.toDouble()) },
                Modifier
                    .weight(1f)
                    .testTag("reader.${setting.identifier}.slider")
                    // Its value as the readout shows it ("16 px"), as
                    // VoiceOver says it, rather than how far along it is.
                    .semantics {
                        contentDescription = label
                        stateDescription = setting.text(shown)
                    },
                valueRange = setting.range.start.toFloat()..setting.range.endInclusive.toFloat(),
                steps = steps,
                onValueChangeFinished = {
                    draft?.let(set)
                    draft = null
                },
                colors = SliderDefaults.colors(
                    thumbColor = Theme.primary, activeTrackColor = Theme.primary, inactiveTrackColor = Theme.muted,
                    activeTickColor = Color.Transparent, inactiveTickColor = Color.Transparent,
                ),
            )
            Step(setting, value, 1, set) { draft = null }
        }
        numericEnds(setting)?.let { (low, high) ->
            Row(Modifier.fillMaxWidth().padding(horizontal = 44.dp).clearAndSetSemantics {}) {
                Text(low, Modifier.weight(1f), Theme.mutedForeground, style = Type.caption)
                Text(high, color = Theme.mutedForeground, style = Type.caption)
            }
        }
    }
}

@Composable
private fun Step(setting: ReaderSettings.Numeric, value: Double, direction: Int, set: (Double) -> Unit, clearDraft: () -> Unit) {
    val atEnd = if (direction > 0) value >= setting.range.endInclusive else value <= setting.range.start
    val label = numericStepLabel(setting, direction)
    Control(
        "reader.${setting.identifier}.${if (direction > 0) "increase" else "decrease"}", label,
        {
            clearDraft()
            set(setting.stepped(value, direction))
        },
        Modifier.size(44.dp), enabled = !atEnd, shape = RoundedCornerShape(8.dp),
    ) {
        Icon(if (direction > 0) Lucide.Plus else Lucide.Minus, 18.dp, tint = if (atEnd) Theme.mutedForeground else Theme.foreground)
    }
}

@Composable
private fun numericLabel(setting: ReaderSettings.Numeric): String = text(
    when (setting) {
        ReaderSettings.Numeric.Size -> R.string.reader_size
        ReaderSettings.Numeric.LineSpacing -> R.string.reader_line_spacing
        ReaderSettings.Numeric.HorizontalMargin -> R.string.reader_horizontal_margins
        ReaderSettings.Numeric.VerticalMargin -> R.string.reader_vertical_margins
    },
)

@Composable
private fun numericStepLabel(setting: ReaderSettings.Numeric, direction: Int): String = text(
    when (setting) {
        ReaderSettings.Numeric.Size -> if (direction > 0) R.string.reader_increase_size else R.string.reader_decrease_size
        ReaderSettings.Numeric.LineSpacing -> if (direction > 0) R.string.reader_increase_line_spacing else R.string.reader_decrease_line_spacing
        ReaderSettings.Numeric.HorizontalMargin -> if (direction > 0) R.string.reader_increase_horizontal_margins else R.string.reader_decrease_horizontal_margins
        ReaderSettings.Numeric.VerticalMargin -> if (direction > 0) R.string.reader_increase_vertical_margins else R.string.reader_decrease_vertical_margins
    },
)

/** Words for the slider's two ends, which say what the number means. */
@Composable
private fun numericEnds(setting: ReaderSettings.Numeric): Pair<String, String>? = when (setting) {
    ReaderSettings.Numeric.Size -> null
    ReaderSettings.Numeric.LineSpacing -> text(R.string.reader_compact) to text(R.string.reader_relaxed)
    ReaderSettings.Numeric.HorizontalMargin, ReaderSettings.Numeric.VerticalMargin -> text(R.string.reader_narrow) to text(R.string.reader_wide)
}

/**
 * One setting's choices as the web reader's settings draw them: a row of
 * buttons, the chosen one filled, or one a row where the labels don't fit,
 * as at large text sizes.
 */
@Composable
internal fun <T> ChoiceSet(
    title: String, options: List<T>, selection: T, raw: (T) -> String, label: @Composable (T) -> String, tag: String,
    disabledReason: String? = null, hint: String? = null, choose: (T) -> Unit,
) {
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(6.dp)) {
        Row(Modifier.semantics(mergeDescendants = true) { heading() }, Arrangement.spacedBy(8.dp), Alignment.Bottom) {
            Text(title, style = Type.subheadline.medium)
            disabledReason?.let { Text(it, color = Theme.mutedForeground, style = Type.caption) }
        }
        val buttons: @Composable (Modifier) -> Unit = { modifier ->
            options.forEach { option ->
                val chosen = option == selection
                val words = label(option)
                Control(
                    "$tag.${raw(option)}", words, { choose(option) }, modifier.heightIn(min = 44.dp), enabled = disabledReason == null,
                    scale = 0.97f, shape = Theme.shape, selected = chosen, role = Role.Tab,
                ) {
                    Box(
                        Modifier
                            .fillMaxWidth()
                            .heightIn(min = 36.dp)
                            .background(if (chosen) Theme.primary else Theme.background, Theme.shape)
                            .border(1.dp, if (chosen) Color.Transparent else Theme.border, Theme.shape)
                            .padding(horizontal = 6.dp),
                        Alignment.Center,
                    ) {
                        Text(words, color = if (chosen) Theme.primaryForeground else Theme.foreground, style = Type.footnote.medium, maxLines = 1)
                    }
                }
            }
        }
        if (Theme.largeText) {
            Column(Modifier.fillMaxWidth()) { buttons(Modifier.fillMaxWidth()) }
        } else {
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) { buttons(Modifier.weight(1f)) }
        }
        hint?.let { Text(it, color = Theme.mutedForeground, style = Type.footnote) }
    }
}

// Fonts

/** Opens the system's file picker in Downloads, where a font someone saved usually is. */
private class PickFont : ActivityResultContracts.OpenDocument() {
    override fun createIntent(context: Context, input: Array<String>): Intent = super.createIntent(context, input).putExtra(
        DocumentsContract.EXTRA_INITIAL_URI, DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:Download"),
    )
}

/**
 * The fonts to read in: the book's own, the bundled ones, and those imported
 * from the device, each name set in its own font where Android can read it,
 * with a way to import another and to remove an imported one.
 */
@Composable
private fun ReaderFontList(model: ReaderModel) {
    val context = LocalContext.current
    val store = model.fontStore
    val imported by store.fonts.collectAsState()
    val scope = rememberCoroutineScope()
    var importError by remember { mutableStateOf<String?>(null) }
    val resources = resources()
    val pick = rememberLauncherForActivityResult(PickFont()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            val (name, size) = withContext(Dispatchers.IO) { describe(context, uri) }
            try {
                val font = withContext(Dispatchers.IO) {
                    store.importFont(name, size) { context.contentResolver.openInputStream(uri) ?: throw IOException("no stream") }
                }
                model.changeSettings { it.copy(font = ReaderFont.Imported(font.id)) }
            } catch (error: FontImportError) {
                importError = when (error) {
                    is FontImportError.WrongType -> resources.getString(R.string.reader_font_wrong_type)
                    is FontImportError.TooLarge -> resources.getString(R.string.reader_font_too_large, error.fileName)
                    is FontImportError.Unreadable -> resources.getString(R.string.reader_font_unreadable, error.fileName)
                    is FontImportError.NotAFont -> resources.getString(R.string.reader_font_not_a_font, error.fileName)
                    is FontImportError.NotSaved -> resources.getString(R.string.reader_font_not_saved, error.fileName)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                // The file's app may refuse it, or fail as it's read.
                importError = resources.getString(R.string.reader_font_import_failed, name)
            }
        }
    }
    val scroll = rememberScrollState()
    Column(
        Modifier.scrollsInPlace(scroll).verticalScroll(scroll).sheetBelow().padding(horizontal = 20.dp).padding(top = 8.dp, bottom = 24.dp).widthIn(max = 560.dp),
        Arrangement.spacedBy(20.dp),
    ) {
        FontRows(model, listOf(ReaderFont.Book to text(R.string.reader_books_font)), removable = false)
        FontSection(text(R.string.reader_included)) {
            FontRows(model, BundledFont.entries.map { ReaderFont.Bundled(it) to it.displayName }, removable = false)
        }
        if (imported.isNotEmpty()) {
            FontSection(text(R.string.reader_imported)) {
                FontRows(model, imported.map { ReaderFont.Imported(it.id) to it.name }, removable = true)
            }
        }
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlineButton(text(R.string.reader_import_font), Lucide.Upload, { pick.launch(arrayOf("*/*")) }, Modifier.testTag("reader.font.import"))
            Text(text(R.string.reader_import_hint), color = Theme.mutedForeground, style = Type.footnote)
        }
    }
    importError?.let { message ->
        AlertDialog(
            { importError = null },
            confirmButton = { TextButton({ importError = null }) { Text(text(R.string.ok), color = Theme.primary) } },
            title = { Text(text(R.string.reader_import_failed)) },
            text = { Text(message) },
            containerColor = Theme.background,
        )
    }
}

/** A picked file's name and size, as the picker gives them. */
private fun describe(context: Context, uri: Uri): Pair<String, Long?> {
    try {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val name = cursor.getString(0) ?: uri.lastPathSegment.orEmpty()
                val size = if (cursor.isNull(1)) null else cursor.getLong(1)
                return name to size
            }
        }
    } catch (_: Exception) {
        // The import that follows says if the file can't be read.
    }
    return uri.lastPathSegment.orEmpty() to null
}

@Composable
private fun FontSection(title: String, content: @Composable () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(title, Modifier.semantics { heading() }, Theme.mutedForeground, style = Type.subheadline.medium)
        content()
    }
}

/** Bordered rows, as the contents draws them. */
@Composable
private fun FontRows(model: ReaderModel, choices: List<Pair<ReaderFont, String>>, removable: Boolean) {
    val context = LocalContext.current
    Column(Modifier.fillMaxWidth().border(1.dp, Theme.border, Theme.shape)) {
        choices.forEachIndexed { index, (choice, name) ->
            if (index > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.border))
            val chosen = choice == model.settings.font
            val preview by produceState<FontFamily?>(null, choice) { if (choice != ReaderFont.Book) value = NoteFont.chosen(choice, context, model.fontStore) }
            Row(Modifier.fillMaxWidth().background(if (chosen) Theme.primary.copy(alpha = 0.1f) else Color.Transparent), verticalAlignment = Alignment.CenterVertically) {
                val pick = { model.changeSettings { it.copy(font = choice) } }
                Row(
                    Modifier
                        .weight(1f)
                        .testTag("reader.font.${choice.raw}")
                        // One node, found by its name and whether it's chosen:
                        // Android reports selected only on a tab.
                        .clearAndSetSemantics {
                            contentDescription = name
                            role = Role.Tab
                            selected = chosen
                            onClick { pick(); true }
                        }
                        .clickable(onClick = pick)
                        .heightIn(min = 44.dp)
                        .padding(start = 12.dp, end = if (removable) 4.dp else 12.dp, top = 10.dp, bottom = 10.dp),
                    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
                ) {
                    Text(
                        name, Modifier.weight(1f),
                        style = Type.body.copy(fontFamily = preview ?: Type.body.fontFamily),
                    )
                    if (chosen) Icon(Lucide.Check, 18.dp, tint = Theme.primary)
                }
                if (removable && choice is ReaderFont.Imported) {
                    Control("reader.font.remove", text(R.string.reader_remove_font, name), {
                        if (model.fontStore.remove(choice.id)) model.fontRemoved(choice)
                    }, Modifier.size(44.dp), shape = RoundedCornerShape(8.dp)) {
                        Icon(Lucide.X, 18.dp, tint = Theme.mutedForeground)
                    }
                }
            }
        }
    }
}

// Search

/** What the search says of where it is, in the iOS app's words. */
@Composable
private fun searchStatus(status: ReaderSearch.Status?): String? {
    val resources = resources()
    return when (status) {
        null -> null
        ReaderSearch.Status.Waiting -> text(R.string.reader_tap_search)
        ReaderSearch.Status.Searching -> text(R.string.reader_searching)
        ReaderSearch.Status.NoResults -> text(R.string.reader_no_results)
        is ReaderSearch.Status.Found -> resources.getQuantityString(R.plurals.reader_results, status.count, status.count)
        is ReaderSearch.Status.At -> text(R.string.reader_result_position, status.position, status.count)
    }
}

/**
 * Search inside the Book: a search field, then each result in its sentence,
 * under its chapter. Choosing one closes the sheet and goes there, leaving
 * the find bar over the page to step through the rest.
 */
@Composable
fun ReaderSearchSheet(search: ReaderSearch, choose: (Int) -> Unit, step: (Boolean) -> Unit, done: () -> Unit) {
    val state by search.state.collectAsState()
    val focus = remember { FocusRequester() }
    var focused by remember { mutableStateOf(false) }
    val keyboard = LocalFocusManager.current
    ReaderSheetFrame(text(R.string.reader_search), "reader.search.done", done) {
        val list = rememberLazyListState()
        LaunchedEffect(Unit) {
            // Back from the page, the chosen result is in view; otherwise the keyboard comes up with the sheet.
            val current = state.current
            if (current == null) {
                focus.requestFocus()
            } else {
                val row = state.groups.sumOf { group -> if (group.results.first().index <= current) 1 + group.results.count { it.index < current } else 0 }
                list.scrollToItem(maxOf(0, row))
            }
        }
        Column(
            Modifier
                .fillMaxHeight(0.92f)
                // The reader's shortcuts, which the sheet would otherwise take.
                .onPreviewKeyEvent { event ->
                    when (ReaderShortcut.of(event.nativeKeyEvent)) {
                        null -> false
                        ReaderShortcut.Search -> true.also { focus.requestFocus() }
                        ReaderShortcut.NextResult -> state.active.also { if (it) step(true) }
                        ReaderShortcut.PreviousResult -> state.active.also { if (it) step(false) }
                        ReaderShortcut.CloseSearch -> true.also {
                            search.close()
                            done()
                        }
                    }
                },
        ) {
            // The field stays above the results as they scroll.
            Row(
                Modifier
                    .padding(horizontal = 16.dp)
                    .padding(top = 4.dp, bottom = 8.dp)
                    .fillMaxWidth()
                    .heightIn(min = 44.dp)
                    .border(1.dp, if (focused) Theme.primary else Theme.input, Theme.shape)
                    .padding(start = 12.dp),
                Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
            ) {
                Icon(Lucide.Search, 16.dp, Modifier.clearAndSetSemantics {}, Theme.mutedForeground)
                val placeholder = text(R.string.reader_search_field)
                Box(Modifier.weight(1f)) {
                    if (state.query.isEmpty()) Text(placeholder, color = Theme.mutedForeground, style = Type.body)
                    BasicTextField(
                        state.query, search::changeQuery,
                        Modifier
                            .fillMaxWidth()
                            .testTag("reader.search.field")
                            .focusRequester(focus)
                            .onFocusChanged { focused = it.isFocused }
                            .semantics { contentDescription = placeholder },
                        textStyle = Type.body.copy(color = Theme.foreground),
                        singleLine = true,
                        cursorBrush = SolidColor(Theme.primary),
                        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Search),
                        keyboardActions = KeyboardActions(onSearch = { search.submit() }),
                    )
                }
                if (state.query.isNotEmpty()) {
                    Control("reader.search.clear", text(R.string.clear_search), {
                        search.changeQuery("")
                        focus.requestFocus()
                    }, Modifier.size(44.dp), shape = RoundedCornerShape(8.dp)) {
                        Icon(Lucide.X, 16.dp, tint = Theme.mutedForeground)
                    }
                }
            }
            val untitled = text(R.string.reader_untitled_section)
            val status = searchStatus(state.status)
            // Every row in the one lazy list, so a word found thousands of times builds only the rows on screen.
            LazyColumn(Modifier.fillMaxWidth().weight(1f).padding(horizontal = 16.dp), list) {
                if (status != null) {
                    item(key = "status") {
                        Row(
                            Modifier.padding(top = 8.dp).testTag("reader.search.status").clearAndSetSemantics {
                                contentDescription = status
                                liveRegion = LiveRegionMode.Polite
                            },
                            Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
                        ) {
                            if (state.searching) CircularProgressIndicator(Modifier.size(14.dp).clearAndSetSemantics {}, Theme.mutedForeground, strokeWidth = 2.dp)
                            Text(status, color = Theme.mutedForeground, style = Type.footnote.tabular)
                        }
                    }
                }
                for (group in state.groups) {
                    item(key = "group-${group.id}") {
                        Text(
                            group.chapter.ifEmpty { untitled }, Modifier.padding(top = 16.dp, bottom = 6.dp).semantics { heading() },
                            Theme.mutedForeground, style = Type.footnote.medium,
                        )
                    }
                    itemsIndexed(group.results, key = { _, item -> item.index }) { position, item ->
                        if (position > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.border))
                        SearchRow(item.result, item.index == state.current) {
                            keyboard.clearFocus()
                            choose(item.index)
                        }
                    }
                }
                // Clear of the keyboard, and of what the sheet hasn't kept
                // clear already, as with three-button navigation.
                item(key = "end") { Spacer(Modifier.windowInsetsBottomHeight(WindowInsets.safeDrawing)) }
            }
        }
    }
}

@Composable
private fun SearchRow(result: ReaderSearch.Result, current: Boolean, choose: () -> Unit) {
    // The match marked as the web's list marks it: Tailwind yellow-300, or yellow-700 in Dark Mode.
    val mark = Theme.searchMatch
    val excerpt: AnnotatedString = buildAnnotatedString {
        append(result.pre)
        withStyle(SpanStyle(background = mark)) { append(result.match) }
        append(result.post)
    }
    Text(
        excerpt,
        Modifier
            .fillMaxWidth()
            .testTag("reader.search.result")
            .semantics { if (current) selected = true }
            .clickable(onClick = choose)
            .background(if (current) Theme.muted else Color.Transparent)
            .heightIn(min = 44.dp)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        Theme.foreground, style = Type.subheadline,
    )
}

/**
 * The search over the page once a result is chosen, as a browser's find
 * bar: where the result is among them, back to the list, previous and next,
 * and close. It stays while the reader turns pages.
 */
@Composable
fun ReaderSearchBar(search: ReaderSearch, state: ReaderSearch.State, modifier: Modifier, showResults: () -> Unit) {
    Box(modifier.fillMaxWidth().padding(horizontal = 16.dp), Alignment.Center) {
        Row(
            Modifier
                .widthIn(max = 420.dp)
                .fillMaxWidth()
                .shadow8()
                .background(Theme.background, CircleShape)
                .border(1.dp, Theme.border, CircleShape)
                .padding(horizontal = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BarControl(Lucide.Search, text(R.string.reader_results_button), "reader.search.results", showResults)
            Text(
                searchStatus(state.status).orEmpty(), Modifier.weight(1f).testTag("reader.search.position"),
                Theme.foreground, style = Type.footnote.medium.tabular, maxLines = 1, textAlign = androidx.compose.ui.text.style.TextAlign.Center,
            )
            BarControl(Lucide.ChevronUp, text(R.string.reader_previous_result_short), "reader.search.previous", search::previous)
            BarControl(Lucide.ChevronDown, text(R.string.reader_next_result_short), "reader.search.next", search::next)
            BarControl(Lucide.X, text(R.string.reader_close_search_short), "reader.search.close", search::close)
        }
    }
}

private fun Modifier.shadow8(): Modifier = this.then(Modifier.shadow(8.dp, CircleShape, ambientColor = Color.Black.copy(alpha = 0.12f), spotColor = Color.Black.copy(alpha = 0.12f)))

@Composable
private fun BarControl(icon: Lucide, label: String, tag: String, action: () -> Unit) {
    Control(tag, label, action, Modifier.size(44.dp)) { FixedIcon(icon, 18.dp, tint = Theme.foreground) }
}
