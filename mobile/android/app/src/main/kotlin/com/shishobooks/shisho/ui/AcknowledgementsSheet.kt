package com.shishobooks.shisho.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Acknowledgement
import com.shishobooks.shisho.core.Acknowledgements
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** A heading's string and what's under it. */
private class AcknowledgementSection(val title: Int, val items: List<Acknowledgement>)

/**
 * What the app ships under licenses that ask to be passed on: FFmpeg, the
 * fonts, the icons, and the libraries the build records, each opening its license in
 * full. Over the account sheet, as the diagnostics are.
 */
@Composable
fun AcknowledgementsSheet(dismiss: () -> Unit) {
    val context = LocalContext.current
    val sections by produceState<List<AcknowledgementSection>?>(null) { value = withContext(Dispatchers.IO) { acknowledgements(context) } }
    var open by remember { mutableStateOf<Acknowledgement?>(null) }
    Sheet(dismiss) { close ->
        val shown = open
        if (shown != null) {
            LicensePage(shown) { open = null }
            return@Sheet
        }
        SheetHeading(text(R.string.acknowledgements)) { SmallPrimaryButton(text(R.string.done), close, Modifier.testTag("acknowledgements.done")) }
        Column(
            Modifier.fillMaxHeight(0.92f).verticalScroll(rememberScrollState()).sheetEnd().padding(start = 20.dp, end = 20.dp, bottom = 24.dp),
            Arrangement.spacedBy(8.dp),
        ) {
            Text(text(R.string.acknowledgements_hint), color = Theme.mutedForeground, style = Type.footnote)
            sections.orEmpty().forEach { section ->
                Text(text(section.title), Modifier.padding(top = 16.dp, start = 4.dp).semantics { heading() }, Theme.mutedForeground, style = Type.footnote.semibold)
                Card(Modifier.fillMaxWidth()) {
                    section.items.forEachIndexed { index, item ->
                        if (index > 0) Hairline()
                        AcknowledgementRow(item) { open = item }
                    }
                }
            }
        }
    }
}

@Composable
private fun AcknowledgementRow(item: Acknowledgement, open: () -> Unit) {
    CardRow(open, Modifier.testTag("acknowledgements.item.${item.name}"), minHeight = 48.dp) {
        Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
            Text(item.name, style = Type.subheadline)
            val detail = item.version?.let { text(R.string.acknowledgement_detail, it, item.license) } ?: item.license
            OneLine(detail, color = Theme.mutedForeground, style = Type.footnote)
        }
        Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
    }
}

/** One item's license texts in full, one after another, as the build bundled them. */
@Composable
private fun LicensePage(item: Acknowledgement, back: () -> Unit) {
    BackHandler(onBack = back)
    val context = LocalContext.current
    val texts by produceState<String?>(null, item) {
        value = withContext(Dispatchers.IO) {
            item.texts.joinToString("\n\n") { path -> Acknowledgements.readable(context.assets.open(path).bufferedReader().use { it.readText() }.trimStart('\n').trimEnd()) }
        }
    }
    Column(Modifier.fillMaxHeight(0.92f)) {
        Row(Modifier.padding(start = 8.dp, end = 20.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            BarButton(Lucide.ChevronLeft, text(R.string.back), back, Modifier.testTag("acknowledgements.back"))
            Text(item.name, Modifier.weight(1f).semantics { heading() }, style = Type.title3.semibold)
        }
        Box(
            Modifier
                .testTag("acknowledgements.text")
                .padding(start = 20.dp, end = 20.dp, bottom = 20.dp)
                .sheetEnd()
                .fillMaxSize()
                .background(Theme.card, Theme.shape)
                .border(1.dp, Theme.border, Theme.shape)
                .verticalScroll(rememberScrollState())
                .padding(12.dp),
        ) { SelectionContainer { Text(texts.orEmpty(), style = Type.caption) } }
    }
}

/** FFmpeg, the reader, the fonts, the icons, and the libraries, from the files the build bundled. */
private fun acknowledgements(context: Context): List<AcknowledgementSection> {
    val libraries = context.resources.openRawResource(R.raw.aboutlibraries).bufferedReader().use { it.readText() }
    val fonts = context.assets.list(Acknowledgements.FONTS).orEmpty().toList()
    return listOf(
        AcknowledgementSection(R.string.acknowledgements_audio, listOf(Acknowledgements.ffmpeg)),
        AcknowledgementSection(R.string.acknowledgements_reader, Acknowledgements.reader),
        AcknowledgementSection(R.string.acknowledgements_fonts, Acknowledgements.fonts(fonts)),
        AcknowledgementSection(R.string.acknowledgements_icons, listOf(Acknowledgements.lucide)),
        AcknowledgementSection(R.string.acknowledgements_libraries, Acknowledgements.libraries(libraries)),
    )
}
