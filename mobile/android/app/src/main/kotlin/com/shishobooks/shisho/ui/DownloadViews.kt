package com.shishobooks.shisho.ui

import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.os.StatFs
import android.webkit.MimeTypeMap
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LocalPinnableContainer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.FileProvider
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.ApiError
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.BookDownloads
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.DownloadMenu
import com.shishobooks.shisho.core.DownloadMenuItem
import com.shishobooks.shisho.core.DownloadRow
import com.shishobooks.shisho.core.DownloadRules
import com.shishobooks.shisho.core.DownloadState
import com.shishobooks.shisho.core.DownloadStatus
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.StoredDownload
import com.shishobooks.shisho.core.ToReadDownloads
import com.shishobooks.shisho.core.bookDownloads as readBookDownloads
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.downloadableFiles
import com.shishobooks.shisho.core.fractionSoFar
import com.shishobooks.shisho.core.notDownloaded
import com.shishobooks.shisho.core.storedDownloads
import com.shishobooks.shisho.core.totalSize
import java.io.File
import java.io.IOException
import java.util.UUID
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

// Words

/**
 * What a Download is doing, in words, for its status line and TalkBack, or
 * null without one. One underway or paused gives the File's size after how
 * far it's got, when [sizeBytes] knows it: the catalog's, which is what the
 * transfer counts against. A size alone would read as what has arrived.
 */
@Composable
fun downloadWords(status: DownloadStatus, sizeBytes: Long? = null): String? = when (status) {
    DownloadStatus.NotDownloaded -> null
    is DownloadStatus.Waiting -> text(
        when (status.wait) {
            DownloadRules.Wait.Wifi -> R.string.waiting_for_wifi
            DownloadRules.Wait.Connection -> R.string.waiting_for_connection
            DownloadRules.Wait.Turn -> R.string.waiting_to_download
        },
    )
    is DownloadStatus.Running -> status.fraction?.let { howFar(R.string.downloading_percent, R.string.downloading_percent_of, it, sizeBytes) }
        ?: text(R.string.downloading)
    is DownloadStatus.Paused -> status.fraction?.let { howFar(R.string.download_paused_percent, R.string.download_paused_percent_of, it, sizeBytes) }
        ?: text(R.string.download_paused)
    DownloadStatus.Downloaded -> text(R.string.downloaded)
    is DownloadStatus.Failed -> status.message?.let { text(R.string.download_failed, it) } ?: text(R.string.download_failed_plain)
}

@Composable
private fun howFar(percent: Int, percentOf: Int, fraction: Double, sizeBytes: Long?): String =
    sizeBytes?.takeIf { it > 0 }?.let { text(percentOf, Format.percent(fraction), noBreak(fileSize(it))) } ?: text(percent, Format.percent(fraction))

/** How far a Download has got, or why it waits, for its stop button's value. */
@Composable
private fun downloadProgressWords(status: DownloadStatus): String =
    (status as? DownloadStatus.Running)?.fraction?.let(Format::percent) ?: downloadWords(status).orEmpty()

/**
 * A Download's line under its Book's title: the File's own name when it
 * isn't the Book's, its format, and how far through it the user is, to tell
 * which can go when space runs low.
 */
@Composable
private fun downloadFacts(item: StoredDownload): String {
    val label = item.displayName.ifEmpty { FileTypes.label(item.fileType) }
    val progress = item.progress
    val how = when {
        item.book.status == "read" || (progress ?: 0.0) >= 0.995 -> text(R.string.finished)
        progress == null || progress <= 0 -> text(R.string.not_started)
        FileTypes.isAudiobook(item.fileType) -> text(R.string.listening_percent, Format.percent(progress))
        else -> text(R.string.reading_percent, Format.percent(progress))
    }
    return listOfNotNull(label.takeUnless { it.equals(item.book.title, ignoreCase = true) }, FileTypes.label(item.fileType), how).joinToString(" · ")
}

/** Whether something that needs the server can be tapped: the strip above the tabs says why when it can't. */
@Composable
fun online(): Boolean = LocalModel.current.connection == Connection.Online

// A File's Download

/**
 * A File's Download button, beside Listen on its Book's page: Download, or
 * Retry after one failed; a ring that fills while it downloads, pausing it
 * when tapped, with Resume inside once paused; or a check with a menu to
 * remove it. Pressed and held while on its way, it offers the File's
 * Download menu, with Stop. A File Type this version doesn't know can't be
 * downloaded.
 */
@Composable
fun DownloadControl(fileId: Long, label: String, supported: Boolean, row: DownloadRow?) {
    val downloads = LocalModel.current.session?.downloads
    val status = downloads?.status(row) ?: DownloadStatus.NotDownloaded
    val tag = "file.download.$fileId"
    var menu by remember { mutableStateOf(false) }
    var downloadMenu by remember { mutableStateOf(false) }
    Box {
        ChoiceMenu(downloadMenu, { downloadMenu = false }) { FileDownloadMenuItems(fileId, supported, row) { downloadMenu = false } }
        when (status) {
            DownloadStatus.NotDownloaded, is DownloadStatus.Failed -> {
                val online = online()
                Control(
                    tag, if (supported) text(R.string.download_named, label) else text(R.string.cannot_download, label),
                    // Downloading needs the server, as listening and reading do.
                    { downloads?.download(listOf(fileId)) }, Modifier.size(44.dp).needsConnection(!supported || online), enabled = supported && online,
                    shape = RoundedCornerShape(10.dp),
                ) {
                    val icon = if (status is DownloadStatus.Failed && supported) Lucide.RotateCcw else Lucide.Download
                    ControlSquare(tinted = supported) { FixedIcon(icon, 18.dp, tint = if (supported) Theme.primary else Theme.mutedForeground) }
                }
            }
            is DownloadStatus.Waiting, is DownloadStatus.Running, is DownloadStatus.Paused -> {
                val paused = status is DownloadStatus.Paused
                val value = downloadProgressWords(status)
                Control(
                    tag, "${text(if (paused) R.string.resume_downloading else R.string.pause_downloading, label)}, $value",
                    { if (paused) downloads?.resumeDownloads(listOf(fileId)) else downloads?.pauseDownloads(listOf(fileId)) }, Modifier.size(44.dp),
                    shape = RoundedCornerShape(10.dp), onLongClick = { downloadMenu = true },
                ) {
                    ControlSquare(tinted = true) {
                        DownloadRing(status.fractionSoFar, moving = !paused, glyph = if (paused) RingGlyph.Resume else RingGlyph.Pause)
                    }
                }
            }
            DownloadStatus.Downloaded -> {
                Control(tag, text(R.string.is_downloaded, label), { menu = true }, Modifier.size(44.dp), shape = RoundedCornerShape(10.dp)) {
                    ControlSquare(tinted = true) { FixedIcon(Lucide.Check, 18.dp, tint = Theme.primary) }
                }
            }
        }
        DropdownMenu(menu, { menu = false }, Modifier.testIds(), shape = Theme.controlShape, containerColor = Theme.card, shadowElevation = 6.dp) {
            DropdownMenuItem(
                { Text(text(R.string.remove_download), color = Theme.destructive, style = Type.subheadline) },
                {
                    menu = false
                    downloads?.remove(listOf(fileId))
                },
                Modifier.testTag("file.removeDownload"),
                leadingIcon = { Icon(Lucide.Trash, 17.dp, tint = Theme.destructive) },
            )
        }
    }
}

/** The round-cornered square the Book page's File actions sit in. */
@Composable
private fun ControlSquare(tinted: Boolean, content: @Composable () -> Unit) {
    Box(
        Modifier.size(40.dp).background((if (tinted) Theme.primary else Theme.mutedForeground).copy(alpha = 0.12f), RoundedCornerShape(10.dp)),
        Alignment.Center,
    ) { content() }
}

/** A line saying where a File's Download stands, under its facts, with the File's [sizeBytes] in the catalog. Nothing without one. */
@Composable
fun DownloadStatusLine(fileId: Long, sizeBytes: Long, row: DownloadRow?, modifier: Modifier = Modifier) {
    val status = LocalModel.current.session?.downloads?.status(row) ?: DownloadStatus.NotDownloaded
    val words = downloadWords(status, sizeBytes) ?: return
    val failed = status is DownloadStatus.Failed
    val icon = when (status) {
        DownloadStatus.Downloaded -> Lucide.Check
        is DownloadStatus.Failed -> Lucide.CircleAlert
        is DownloadStatus.Waiting -> when (status.wait) {
            DownloadRules.Wait.Wifi -> Lucide.Wifi
            DownloadRules.Wait.Connection -> Lucide.WifiOff
            DownloadRules.Wait.Turn -> Lucide.Download
        }
        is DownloadStatus.Paused -> Lucide.Pause
        else -> Lucide.Download
    }
    Row(
        modifier.testTag("file.downloadStatus.$fileId").clearAndSetSemantics { contentDescription = words },
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        val color = if (failed) Theme.destructive else Theme.mutedForeground
        Icon(icon, 13.dp, tint = color)
        Text(words, color = color, style = Type.footnote.medium.tabular, maxLines = 3)
    }
}

/** What a Download's ring shows inside: what tapping it does. */
enum class RingGlyph { Stop, Pause, Resume }

/**
 * A ring that fills as a Download goes, around what tapping it does, a stop
 * square unless [glyph] says otherwise; it turns while the size isn't known
 * or it waits. One not moving, as a paused Download, shows only how far it
 * got.
 */
@Composable
fun DownloadRing(fraction: Double?, moving: Boolean = true, glyph: RingGlyph = RingGlyph.Stop) {
    val primary = Theme.primary
    val turning = if (fraction == null && moving) {
        rememberInfiniteTransition(label = "ring").animateFloat(0f, 360f, infiniteRepeatable(tween(1000, easing = LinearEasing), RepeatMode.Restart), label = "turn").value
    } else {
        0f
    }
    Box(Modifier.size(20.dp).clearAndSetSemantics {}, Alignment.Center) {
        Canvas(Modifier.size(20.dp)) {
            val stroke = 2.5.dp.toPx()
            drawCircle(primary.copy(alpha = 0.2f), radius = size.minDimension / 2 - stroke / 2, style = Stroke(stroke))
            val sweep = if (fraction != null) 360f * maxOf(0.02f, fraction.toFloat()) else if (moving) 90f else 0f
            if (sweep > 0f) drawArc(primary, -90f + turning, sweep, false, style = Stroke(stroke, cap = StrokeCap.Round), topLeft = Offset(stroke / 2, stroke / 2), size = Size(size.width - stroke, size.height - stroke))
        }
        when (glyph) {
            RingGlyph.Stop -> Box(Modifier.size(7.dp).background(primary, RoundedCornerShape(1.5.dp)))
            RingGlyph.Pause -> Row(horizontalArrangement = Arrangement.spacedBy(2.5.dp)) {
                repeat(2) { Box(Modifier.size(2.5.dp, 8.dp).background(primary, RoundedCornerShape(1.dp))) }
            }
            RingGlyph.Resume -> FixedIcon(Lucide.Download, 11.dp, tint = primary)
        }
    }
}

/**
 * The File page's actions: Download, or where its Download stands, with
 * Pause or Resume while it's on its way, and Share, which sends the File out
 * with Shisho's current metadata. They sit side by side, or one over the
 * other at large text sizes or when the screen is too narrow for them.
 */
@Composable
fun FileActions(fileId: Long, label: String, supported: Boolean, row: DownloadRow?, sizeBytes: Long, modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val downloads = model.session?.downloads
    val status = downloads?.status(row) ?: DownloadStatus.NotDownloaded
    val value = downloadWords(status)
    val replacing = row?.replacing == true
    var confirmingStop by rememberSaveable { mutableStateOf(false) }
    val download: @Composable (Modifier) -> Unit = { width ->
        val tagged = width.testTag("file.download")
        when (status) {
            DownloadStatus.NotDownloaded, is DownloadStatus.Failed -> OutlineButton(
                text(if (supported) R.string.download else R.string.not_supported_short), Lucide.Download, { downloads?.download(listOf(fileId)) },
                tagged.needsConnection(!supported || online()), enabled = supported && online(),
                description = listOfNotNull(if (supported) text(R.string.download_named, label) else text(R.string.cannot_download, label), value).joinToString(", "),
            )
            // Short, as it shares the row with Pause and Share. Stopping a
            // replacement on its way removes the copy here too.
            is DownloadStatus.Waiting, is DownloadStatus.Running, is DownloadStatus.Paused -> if (replacing) {
                OutlineButton(
                    text(R.string.remove), Lucide.Trash, { confirmingStop = true }, tagged, destructive = true,
                    description = listOfNotNull(text(R.string.remove_download_named, label), value).joinToString(", "),
                )
            } else {
                OutlineButton(
                    text(R.string.stop), Lucide.X, { confirmingStop = true }, tagged,
                    description = listOfNotNull(text(R.string.stop_downloading, label), value).joinToString(", "),
                )
            }
            // Short, as it shares the row with Share; the line under them
            // says it's downloaded.
            DownloadStatus.Downloaded -> OutlineButton(
                text(R.string.remove), Lucide.Trash, { downloads?.remove(listOf(fileId)) }, tagged, destructive = true,
                description = listOfNotNull(text(R.string.remove_download_named, label), value).joinToString(", "),
            )
        }
    }
    val onItsWay = status is DownloadStatus.Waiting || status is DownloadStatus.Running || status is DownloadStatus.Paused
    val pause: @Composable (Modifier) -> Unit = { width ->
        val paused = status is DownloadStatus.Paused
        OutlineButton(
            text(if (paused) R.string.resume else R.string.pause), if (paused) Lucide.Download else Lucide.Pause,
            { if (paused) downloads?.resumeDownloads(listOf(fileId)) else downloads?.pauseDownloads(listOf(fileId)) },
            width.testTag(if (paused) "file.resumeDownload" else "file.pauseDownload"),
            description = text(if (paused) R.string.resume_downloading else R.string.pause_downloading, label),
            // Narrower padding, so "Resume" keeps one line beside two other
            // buttons on more screens.
            compact = !Theme.largeText,
        )
    }
    Column(modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterHorizontally) {
        val shares = supported && model.session != null
        SideBySideOrStacked(Theme.largeText, 10.dp, Modifier.fillMaxWidth()) {
            if (onItsWay) pause(Modifier)
            download(Modifier)
            if (shares) ShareFileButton(fileId, label, enabled = online())
        }
        DownloadStatusLine(fileId, sizeBytes, row)
    }
    // One that finished or failed meanwhile has nothing to stop.
    LaunchedEffect(onItsWay) { if (!onItsWay) confirmingStop = false }
    if (confirmingStop) {
        ConfirmDialog(
            text(if (replacing) R.string.remove_file_download_title else R.string.stop_downloading_file_title),
            text(if (replacing) R.string.remove_download else R.string.stop_download), "file.download.stop", { confirmingStop = false },
            text(if (replacing) R.string.remove_file_download_message else R.string.stop_downloading_file_message),
        ) {
            confirmingStop = false
            // One that arrived meanwhile stays.
            downloads?.stop(listOf(fileId))
        }
    }
}

/**
 * Buttons side by side at equal widths while every label fits on one line,
 * else one over the other at full width, as on a narrow screen, or always
 * when stacked says so.
 */
@Composable
private fun SideBySideOrStacked(stacked: Boolean, spacing: Dp, modifier: Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier) { buttons, constraints ->
        val gap = spacing.roundToPx()
        val count = buttons.size
        val widest = buttons.maxOfOrNull { it.maxIntrinsicWidth(Constraints.Infinity) } ?: 0
        val sideBySide = !stacked && constraints.hasBoundedWidth && count * widest + (count - 1) * gap <= constraints.maxWidth
        if (sideBySide) {
            val each = (constraints.maxWidth - (count - 1) * gap) / count.coerceAtLeast(1)
            val placed = buttons.map { it.measure(Constraints.fixedWidth(each)) }
            val height = placed.maxOfOrNull { it.height } ?: 0
            layout(constraints.maxWidth, height) {
                placed.forEachIndexed { index, button -> button.placeRelative(index * (each + gap), (height - button.height) / 2) }
            }
        } else {
            val placed = buttons.map { it.measure(constraints.copy(minHeight = 0)) }
            val height = placed.sumOf { it.height } + (placed.size - 1).coerceAtLeast(0) * gap
            layout(placed.maxOfOrNull { it.width } ?: 0, height) {
                var y = 0
                placed.forEach { button ->
                    button.placeRelative(0, y)
                    y += button.height + gap
                }
            }
        }
    }
}

// A whole Book

/**
 * Downloads a whole Book from the top of its page, under Listen: its Files
 * at once, supplements included, as a quiet outlined control. It says how
 * much it will download, fills while it downloads and stops it when tapped,
 * and once everything is here offers removing it.
 */
@Composable
fun BookDownloadButton(bookId: Long, modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val downloads = model.session?.downloads
    val book by observed("bookDownloads", bookId) { readBookDownloads(it, bookId) }
    val current = book ?: return
    val phase = current.phase(if (current.isDownloading) downloads?.progress.orEmpty() else emptyMap(), downloads?.wait)
    var confirmingStop by rememberSaveable { mutableStateOf(false) }
    var confirmingRemove by rememberSaveable { mutableStateOf(false) }
    when (phase) {
        BookDownloads.Phase.Unavailable -> return
        is BookDownloads.Phase.NotDownloaded, is BookDownloads.Phase.PartlyDownloaded -> {
            val (files, bytes) = if (phase is BookDownloads.Phase.NotDownloaded) phase.files to phase.bytes else (phase as BookDownloads.Phase.PartlyDownloaded).files to phase.bytes
            val size = fileSize(bytes)
            val title = when {
                phase is BookDownloads.Phase.PartlyDownloaded -> text(R.string.download_rest_size, size)
                files > 1 -> text(R.string.download_all_size, size)
                else -> text(R.string.download_size, size)
            }
            // Downloading needs the server, as listening and reading do.
            BookDownloadRow("book.download", title, { downloads?.downloadBook(bookId) }, modifier.needsConnection(online()), online()) {
                Icon(Lucide.Download, 15.dp)
                Text(title, style = Type.footnote.medium.tabular)
            }
        }
        is BookDownloads.Phase.Downloading, is BookDownloads.Phase.Paused -> {
            val paused = phase is BookDownloads.Phase.Paused
            val fraction = if (phase is BookDownloads.Phase.Downloading) phase.fraction else (phase as BookDownloads.Phase.Paused).fraction
            // Held, as for Wi-Fi, it says why rather than a percentage that isn't moving.
            val waitWords = (phase as? BookDownloads.Phase.Downloading)?.waiting?.let { downloadWords(DownloadStatus.Waiting(it)) }
            val bytes = if (phase is BookDownloads.Phase.Downloading) phase.bytes else (phase as BookDownloads.Phase.Paused).bytes
            val words = when {
                paused -> downloadWords(DownloadStatus.Paused(fraction), bytes) ?: text(R.string.download_paused)
                else -> waitWords ?: downloadWords(DownloadStatus.Running(fraction), bytes) ?: text(R.string.downloading)
            }
            val size = bytes.takeIf { it > 0 }?.let { fileSize(it) }
            val value = if (paused) words else waitWords ?: fraction?.let { fraction ->
                val percent = Format.percent(fraction)
                size?.let { text(R.string.position_of, percent, it) } ?: percent
            } ?: text(R.string.downloading)
            // While only a replaced File's new copy is on its way, stopping
            // it would leave the old copy, so there's nothing to stop: it
            // stays at full strength, saying it's downloading, but doesn't
            // take taps.
            val stoppable = current.cancellable.isNotEmpty()
            val label = if (stoppable) text(R.string.stop_downloading_book) else if (paused) words else text(R.string.downloading)
            BookDownloadRow(
                "book.download", listOf(label, value).distinct().joinToString(", "), { confirmingStop = true }, modifier, tappable = stoppable,
            ) {
                DownloadRing(fraction, moving = !paused)
                Text(words, style = Type.footnote.medium.tabular)
            }
        }
        is BookDownloads.Phase.Downloaded -> {
            val size = fileSize(phase.bytes)
            BookDownloadRow("book.download", text(R.string.downloaded_spoken, size), { confirmingRemove = true }, modifier) {
                Icon(Lucide.Check, 15.dp)
                Text(text(R.string.downloaded_size, size), style = Type.footnote.medium.tabular)
            }
        }
    }
    if (confirmingStop) {
        ConfirmDialog(
            text(R.string.stop_downloading_book_title), text(R.string.stop_download), "book.download.stop", { confirmingStop = false },
            // Stopping deletes what's partway, so only Files already here stay: a Book with none says nothing about it.
            text(R.string.stop_downloading_book_message).takeIf { current.hasDownloaded },
        ) {
            confirmingStop = false
            downloads?.cancelBook(bookId)
        }
    }
    if (confirmingRemove) {
        ConfirmDialog(
            text(R.string.remove_book_downloads_title), text(R.string.remove_download), "book.download.remove", { confirmingRemove = false }, text(R.string.remove_book_downloads_message),
        ) {
            confirmingRemove = false
            downloads?.removeBook(bookId)
        }
    }
}

/** The whole-Book control's outline: dimmed while it's disabled, and only words for TalkBack while it isn't tappable. */
@Composable
private fun BookDownloadRow(
    tag: String, label: String, onClick: () -> Unit, modifier: Modifier, enabled: Boolean = true, tappable: Boolean = true, content: @Composable () -> Unit,
) {
    val row: @Composable () -> Unit = {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 40.dp).background(Theme.card, Theme.shape).outlined().padding(horizontal = 12.dp, vertical = 8.dp),
            Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
        ) { content() }
    }
    if (tappable) {
        Control(tag, label, onClick, modifier.fillMaxWidth(), enabled = enabled, scale = 0.98f, shape = Theme.shape) { row() }
    } else {
        Box(modifier.fillMaxWidth().testTag(tag).clearAndSetSemantics { contentDescription = label }) { row() }
    }
}

@Composable
private fun Modifier.outlined(shape: androidx.compose.ui.graphics.Shape = Theme.shape): Modifier = border(1.dp, Theme.border, shape)

// Press-and-hold menus

/**
 * A Book's Download items for its press-and-hold menu, in a grid or on a
 * shelf: Download its Files, supplements included, Pause, Resume and Stop
 * Download while they're on their way, and Remove Download once something
 * is here.
 * downloads is the Book's entry from [booksDownloads], null when it has
 * none. Each item closes the menu.
 */
@Composable
fun BookDownloadMenuItems(book: BookSummary, downloads: BookDownloads?, close: () -> Unit) {
    val manager = LocalModel.current.session?.downloads
    DownloadMenu.book(downloads, book.fileTypes).forEach { item ->
        when (item) {
            DownloadMenuItem.Download -> MenuItem(
                text(R.string.download), "book.menu.download",
                {
                    close()
                    manager?.downloadBook(book.id)
                },
                Lucide.Download, enabled = online(),
            )
            DownloadMenuItem.Pause -> MenuItem(
                text(R.string.pause_download), "book.menu.pauseDownload",
                {
                    close()
                    manager?.pauseDownloads(downloads?.pausable.orEmpty())
                },
                Lucide.Pause,
            )
            DownloadMenuItem.Resume -> MenuItem(
                text(R.string.resume_download), "book.menu.resumeDownload",
                {
                    close()
                    manager?.resumeDownloads(downloads?.resumable.orEmpty())
                },
                Lucide.Download,
            )
            DownloadMenuItem.Cancel -> MenuItem(
                text(R.string.stop_download), "book.menu.cancelDownload",
                {
                    close()
                    manager?.cancelBook(book.id)
                },
                Lucide.X,
            )
            DownloadMenuItem.Remove -> MenuItem(
                text(R.string.remove_download), "book.menu.removeDownload",
                {
                    close()
                    manager?.removeBook(book.id)
                },
                Lucide.Trash, destructive = true,
            )
        }
    }
}

/**
 * One File's Download items for its press-and-hold menu, as its Download
 * button offers them. A replaced File's new copy comes with its old one
 * still here, which stopping it removes too, so it says Remove.
 */
@Composable
fun FileDownloadMenuItems(fileId: Long, supported: Boolean, row: DownloadRow?, close: () -> Unit) {
    val manager = LocalModel.current.session?.downloads
    val status = manager?.status(row) ?: DownloadStatus.NotDownloaded
    DownloadMenu.file(status, row?.replacing == true, supported).forEach { item ->
        val act = { action: () -> Unit ->
            close()
            action()
        }
        when (item) {
            DownloadMenuItem.Download -> MenuItem(
                text(R.string.download), "file.menu.download.$fileId", { act { manager?.download(listOf(fileId)) } }, Lucide.Download, enabled = online(),
            )
            DownloadMenuItem.Pause -> MenuItem(
                text(R.string.pause_download), "file.menu.pauseDownload.$fileId", { act { manager?.pauseDownloads(listOf(fileId)) } }, Lucide.Pause,
            )
            DownloadMenuItem.Resume -> MenuItem(
                text(R.string.resume_download), "file.menu.resumeDownload.$fileId", { act { manager?.resumeDownloads(listOf(fileId)) } }, Lucide.Download,
            )
            DownloadMenuItem.Cancel -> MenuItem(text(R.string.stop_download), "file.menu.cancelDownload.$fileId", { act { manager?.stop(listOf(fileId)) } }, Lucide.X)
            DownloadMenuItem.Remove -> MenuItem(
                text(R.string.remove_download), "file.menu.removeDownload.$fileId", { act { manager?.remove(listOf(fileId)) } }, Lucide.Trash, destructive = true,
            )
        }
    }
}

/** Whether a File's press-and-hold menu has any Download items. */
@Composable
fun hasFileDownloadItems(supported: Boolean, row: DownloadRow?): Boolean {
    val status = LocalModel.current.session?.downloads?.status(row) ?: DownloadStatus.NotDownloaded
    return DownloadMenu.file(status, row?.replacing == true, supported).isNotEmpty()
}

// A cell's mark

/**
 * A Book cell's Download mark at its cover's bottom right: a ring filling
 * while any of its Files is on its way, then the downloaded mark. Only a
 * cell downloading reads the transfers' progress, so the rest of a grid
 * isn't redrawn as bytes arrive.
 */
@Composable
fun BookDownloadMark(downloads: BookDownloads?, modifier: Modifier = Modifier) {
    when {
        downloads == null -> {}
        downloads.isDownloading -> {
            val fraction = downloads.fraction(LocalModel.current.session?.downloads?.progress.orEmpty())
            // Paused, it stays still.
            CoverDownloadProgress(if (downloads.isPaused) fraction ?: 0.0 else fraction, modifier.testTag("book.downloading"))
        }
        downloads.hasDownloaded -> CoverDownloadBadge(modifier.testTag("book.downloaded"))
    }
}

/** Where a Book's Downloads stand, for what TalkBack says of its cell: "Downloading, 40%", "Paused, 40%", or "Downloaded". */
@Composable
fun bookDownloadWords(downloads: BookDownloads?): String? = when {
    downloads == null -> null
    downloads.isDownloading -> {
        val fraction = downloads.fraction(LocalModel.current.session?.downloads?.progress.orEmpty())
        when {
            downloads.isPaused -> fraction?.let { text(R.string.paused_book_percent, Format.percent(it)) } ?: text(R.string.download_paused)
            else -> fraction?.let { text(R.string.downloading_book_percent, Format.percent(it)) } ?: text(R.string.downloading)
        }
    }
    downloads.hasDownloaded -> text(R.string.downloaded)
    else -> null
}

// A Series' or List's Books

/** Download All for a Series or a List, in its bar: every File this version can download of every Book in it. It says when they're all downloaded. */
@Composable
fun DownloadAllButton(seriesId: Long? = null, listId: Long? = null) {
    val model = LocalModel.current
    val files by observed("downloadAll", seriesId, listId) { db ->
        val ids = downloadableFiles(db, seriesId, listId)
        ids to notDownloaded(db, ids)
    }
    val (ids, missing) = files ?: return
    if (ids.isEmpty()) return
    val label = if (missing == 0) text(R.string.all_downloaded) else "${text(R.string.download_all)}, ${countOf(R.plurals.files_missing, missing)}"
    // Queued counts too: what's on its way needs nothing more.
    Control(
        "downloadAll", label, { model.session?.downloads?.download(ids) }, Modifier.size(48.dp).needsConnection(missing == 0 || online()),
        enabled = missing > 0 && online(),
    ) {
        FixedIcon(if (missing == 0) Lucide.Check else Lucide.Download, 22.dp, tint = if (missing == 0) Theme.mutedForeground else Theme.foreground)
    }
}

// Sharing

/**
 * Shares a File out of the app through the system share sheet, as the
 * server generates it, so the copy carries Shisho's current metadata (ADR
 * 0022). The server builds it first, which can take a while for a large
 * File, so it says it's preparing and can be cancelled. enabled is false
 * while the server can't be reached.
 */
@Composable
fun ShareFileButton(fileId: Long, label: String, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val model = LocalModel.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var preparing by remember { mutableStateOf<Job?>(null) }
    var failure by remember { mutableStateOf<String?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    val resources = resources()
    // A share still preparing when the page goes, or another account takes
    // over, is dropped rather than shown over another screen.
    DisposableEffect(Unit) { onDispose { preparing?.cancel() } }
    // Not when it's only scrolled away: in a lazy list, as the File page's,
    // its item stays built while it prepares, and while it says why it failed.
    val pinnable = LocalPinnableContainer.current
    val busy = preparing != null || failure != null
    DisposableEffect(pinnable, busy) {
        val pin = if (busy) pinnable?.pin() else null
        onDispose { pin?.release() }
    }
    val spoken = if (preparing != null) text(R.string.preparing_to_share, label) else text(R.string.share_named, label)
    Control(
        "file.share", spoken,
        {
            val running = preparing
            if (running != null) {
                running.cancel()
                preparing = null
            } else {
                val session = model.session ?: return@Control
                failure = null
                val current = ++attempt
                preparing = scope.launch {
                    val shared = File(context.cacheDir, "shared")
                    val folder = File(shared, UUID.randomUUID().toString())
                    try {
                        val partial = File(folder, "file")
                        withContext(Dispatchers.IO) {
                            // An app sent a copy may read it some time after
                            // the share sheet closes, so earlier copies stay
                            // a while; the system clears the cache too.
                            val stale = System.currentTimeMillis() - SHARED_KEPT_MS
                            shared.listFiles()?.filter { it.lastModified() < stale }?.forEach { it.deleteRecursively() }
                            folder.mkdirs()
                        }
                        val fetched = session.client.share(fileId, partial)
                        val named = File(folder, fetched.filename ?: "file-$fileId")
                        if (!withContext(Dispatchers.IO) { partial.renameTo(named) }) throw IOException("couldn't name the shared copy")
                        if (model.session === session) shareFile(context, named)
                    } catch (error: CancellationException) {
                        withContext(NonCancellable + Dispatchers.IO) { folder.deleteRecursively() }
                        throw error
                    } catch (error: Exception) {
                        withContext(Dispatchers.IO) { folder.deleteRecursively() }
                        if (attempt == current && model.session === session) {
                            failure = (error as? ApiError)?.let { resources.message(it) } ?: describe(error)
                        }
                    } finally {
                        if (attempt == current) preparing = null
                    }
                }
            }
        },
        // The server makes the copy it shares; one preparing can still be cancelled.
        modifier.fillMaxWidth().needsConnection(enabled || preparing != null), enabled = enabled || preparing != null, scale = 0.98f, shape = Theme.controlShape,
    ) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).background(Theme.card, Theme.controlShape).outlined(Theme.controlShape).padding(horizontal = 16.dp, vertical = 8.dp),
            Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
        ) {
            if (preparing != null) {
                CircularProgressIndicator(Modifier.size(16.dp), Theme.foreground, strokeWidth = 2.dp)
                Text(text(R.string.preparing), style = Type.headline.medium)
            } else {
                Icon(Lucide.Share, 19.dp)
                Text(text(R.string.share), style = Type.headline.medium)
            }
        }
    }
    failure?.let { message ->
        AlertDialog(
            { failure = null },
            modifier = Modifier.testIds(),
            title = { Text(text(R.string.could_not_share), style = Type.title3.semibold) },
            text = { Text(message, style = Type.subheadline) },
            confirmButton = { TextButton({ failure = null }) { Text(text(R.string.ok), color = Theme.primary, style = Type.subheadline.semibold) } },
            shape = Theme.cardShape, containerColor = Theme.card, titleContentColor = Theme.foreground, tonalElevation = 0.dp,
        )
    }
}

/** How long a shared copy is kept for the app it was sent to. */
private const val SHARED_KEPT_MS = 60 * 60 * 1000L

/** Opens the system share sheet with file, as its type, so the sheet offers the apps that take it. */
/** The types Shisho serves that an older Android's own list may not have. */
private val SHARED_TYPES = mapOf("m4b" to "audio/mp4", "mp3" to "audio/mpeg", "m4a" to "audio/mp4", "cbz" to "application/vnd.comicbook+zip", "epub" to "application/epub+zip")

private fun shareFile(context: Context, file: File) {
    val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", file)
    val extension = file.extension.lowercase()
    // Older Androids don't know every type Shisho serves, which leaves apps
    // that take audio out of the chooser.
    val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(extension) ?: SHARED_TYPES[extension] ?: "application/octet-stream"
    val send = Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    send.clipData = ClipData.newRawUri(file.name, uri)
    context.startActivity(Intent.createChooser(send, null))
}

// The Downloads tab

/**
 * Everything downloaded and on its way, the space it takes, and the
 * Download settings behind the gear: the Storage screen, as the prototype's
 * Downloads tab (variant E). Removing a Download frees its space at once.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DownloadsScreen() {
    val model = LocalModel.current
    val downloads by observed("downloads") { storedDownloads(it) }
    val scroll = rememberScrollState()
    val showsTitle by remember { derivedStateOf { scroll.value > 60 } }
    var confirmingRemoveAll by rememberSaveable { mutableStateOf(false) }
    val asked = model.scrollToTop[AppTab.Downloads] ?: 0
    val seen = remember { asked }
    LaunchedEffect(asked) { if (asked != seen) scroll.animateScrollTo(0) }
    Column(Modifier.fillMaxSize()) {
        RootTopBar(text(R.string.downloads), showsTitle) {
            BarButton(Lucide.Settings, text(R.string.download_settings), { model.push(Route.DownloadSettings) }, Modifier.testTag("downloads.settings"))
        }
        Column(Modifier.fillMaxSize().verticalScroll(scroll), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(Modifier.widthIn(max = 680.dp).fillMaxWidth().padding(start = PageMargin, end = PageMargin, bottom = 32.dp), Arrangement.spacedBy(20.dp)) {
                Column {
                    TabHeading(text(R.string.downloads), Modifier.padding(top = 4.dp))
                    AppNotices()
                }
                val shown = downloads ?: return@Column
                Summary(shown)
                if (shown.isEmpty()) {
                    EmptyNotice(text(R.string.no_downloads), Lucide.Download, Modifier.testTag("downloads.empty"), text(R.string.no_downloads_hint))
                } else {
                    Section(text(R.string.downloading_heading), shown.filter { it.state != DownloadState.Done })
                    Section(text(R.string.downloaded_heading), shown.filter { it.state == DownloadState.Done })
                    OutlineButton(text(R.string.remove_all_downloads), Lucide.Trash, { confirmingRemoveAll = true }, Modifier.testTag("downloads.removeAll"), destructive = true)
                }
            }
        }
    }
    if (confirmingRemoveAll) {
        ConfirmDialog(
            text(R.string.remove_all_downloads_title), text(R.string.remove_all_downloads), "downloads.removeAll.confirm", { confirmingRemoveAll = false }, text(R.string.remove_all_downloads_message),
        ) {
            confirmingRemoveAll = false
            model.session?.downloads?.removeAll()
        }
    }
}

/** The space Downloads take, and what's left on the device. */
@Composable
private fun Summary(downloads: List<StoredDownload>) {
    val context = LocalContext.current
    val used = totalSize(downloads)
    val free = remember(downloads) { runCatching { StatFs(context.filesDir.path).availableBytes }.getOrNull() }
    val count = downloads.count { it.state == DownloadState.Done }
    val coming = downloads.count { it.state == DownloadState.Queued }
    val parts = listOfNotNull(
        countOf(R.plurals.downloads_count, count),
        coming.takeIf { it > 0 }?.let { text(R.string.on_the_way, it) },
        free?.let { text(R.string.available_space, fileSize(it)) },
    )
    Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, Arrangement.spacedBy(4.dp)) {
        Text(fileSize(used), Modifier.testTag("downloads.used"), style = Type.geist(30.sp).bold.tabular)
        Text(parts.joinToString(" · "), color = Theme.mutedForeground, style = Type.subheadline)
    }
}

@Composable
private fun Section(title: String, items: List<StoredDownload>) {
    if (items.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(title, Modifier.semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
        Card(Modifier.fillMaxWidth()) {
            items.forEachIndexed { index, item ->
                if (index > 0) Hairline()
                DownloadRowView(item)
            }
        }
    }
}

/** One Download: its cover, Book, File, and size or progress, opening its Book, with a button to remove it. */
@Composable
private fun DownloadRowView(item: StoredDownload) {
    val model = LocalModel.current
    val downloads = model.session?.downloads
    val row = DownloadRow(item.fileId, item.fileType, item.state, item.sizeBytes, item.error, item.replacing, item.paused, item.pausedFraction)
    val status = downloads?.status(row) ?: DownloadStatus.Downloaded
    val facts = downloadFacts(item)
    val line = if (item.state == DownloadState.Done) fileSize(item.sizeBytes) else downloadWords(status, item.fileSizeBytes).orEmpty()
    val label = item.displayName.ifEmpty { FileTypes.label(item.fileType) }
    val removable = item.state == DownloadState.Done || item.replacing
    var menu by remember { mutableStateOf(false) }
    val togglePause = { if (item.paused) downloads?.resumeDownloads(listOf(item.fileId)) else downloads?.pauseDownloads(listOf(item.fileId)) }
    Row(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Box(Modifier.weight(1f)) {
            Control(
                "downloads.row", listOf(item.book.title, facts, line).joinToString(", "), { model.push(Route.Book(item.book)) },
                Modifier.fillMaxWidth(), scale = 0.98f, shape = Theme.shape, hint = text(R.string.opens_book), onLongClick = { menu = true },
            ) {
                Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    // The File's own cover, so the row shows the edition it is.
                    Box(Modifier.width(44.dp), Alignment.Center) {
                        Cover(item.book, if (FileTypes.isAudiobook(item.fileType)) 44.dp else 34.dp, file = CoverFile(item.fileId, item.fileType, item.coverVersion))
                    }
                    Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
                        Text(item.book.title, style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Text(facts, color = Theme.mutedForeground, style = Type.footnote, maxLines = if (Theme.largeText) 4 else 1, overflow = TextOverflow.Ellipsis)
                        Text(line, color = if (item.state == DownloadState.Failed) Theme.destructive else Theme.mutedForeground, style = Type.footnote.tabular, maxLines = 3)
                    }
                }
            }
            // Pressing and holding the row offers the same, as on iOS.
            ChoiceMenu(menu, { menu = false }) {
                if (item.state == DownloadState.Queued) {
                    MenuItem(
                        text(if (item.paused) R.string.resume_download else R.string.pause_download),
                        if (item.paused) "downloads.row.resume" else "downloads.row.pause",
                        {
                            menu = false
                            togglePause()
                        },
                        if (item.paused) Lucide.Download else Lucide.Pause,
                    )
                }
                MenuItem(
                    text(if (removable) R.string.remove_download else R.string.stop_download), "downloads.row.remove",
                    {
                        menu = false
                        downloads?.remove(listOf(item.fileId))
                    },
                    Lucide.Trash, destructive = true,
                )
            }
        }
        // One on its way pauses, or resumes, beside its stop button.
        if (item.state == DownloadState.Queued) {
            Control(
                if (item.paused) "downloads.resume" else "downloads.pause",
                text(if (item.paused) R.string.resume_downloading_of else R.string.pause_downloading_of, item.book.title, label),
                { togglePause() },
                Modifier.size(44.dp),
            ) { FixedIcon(if (item.paused) Lucide.Download else Lucide.Pause, 18.dp, tint = Theme.mutedForeground) }
        }
        Control(
            "downloads.remove",
            if (removable) text(R.string.remove_download_of, item.book.title, label) else text(R.string.stop_downloading_of, item.book.title, label),
            { downloads?.remove(listOf(item.fileId)) }, Modifier.size(44.dp),
        ) { FixedIcon(if (removable) Lucide.Trash else Lucide.X, 18.dp, tint = Theme.mutedForeground) }
    }
}

/**
 * How many Books from the top of To Read download, under the setting that
 * turns it on. TalkBack adjusts it as one control, as a slider.
 */
@Composable
private fun ToReadCountStepper(count: Int, onChange: (Int) -> Unit) {
    val range = ToReadDownloads.COUNTS
    val label = text(R.string.to_read_count_label)
    Row(
        Modifier
            .testTag("downloads.toReadCount")
            .fillMaxWidth()
            .padding(start = 16.dp, end = 8.dp, bottom = 6.dp)
            .heightIn(min = 44.dp)
            .clearAndSetSemantics {
                contentDescription = label
                stateDescription = "$count"
                progressBarRangeInfo = ProgressBarRangeInfo(count.toFloat(), range.first.toFloat()..range.last.toFloat(), range.last - range.first - 1)
                setProgress { value ->
                    onChange(value.roundToInt().coerceIn(range))
                    true
                }
            },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(countOf(R.plurals.to_read_count, count), Modifier.weight(1f), style = Type.subheadline.tabular)
        StepButton(Lucide.Minus, count > range.first) { onChange(count - 1) }
        StepButton(Lucide.Plus, count < range.last) { onChange(count + 1) }
    }
}

/** One of a stepper's two buttons, which its row speaks for. */
@Composable
private fun StepButton(icon: Lucide, enabled: Boolean, onClick: () -> Unit) {
    Box(Modifier.size(44.dp).clickable(enabled = enabled, onClick = onClick), Alignment.Center) {
        ControlSquare(tinted = enabled) { Box(Modifier.fillMaxSize(), Alignment.Center) { FixedIcon(icon, 18.dp, tint = if (enabled) Theme.primary else Theme.mutedForeground) } }
    }
}

/** The Download settings, on a page of their own behind the Downloads tab's gear, since they're set once and rarely changed. */
@Composable
fun DownloadSettingsScreen() {
    val model = LocalModel.current
    val settings = model.downloadSettings
    val waitingForWifi = settings.wifiOnly && model.session?.downloads?.wait == DownloadRules.Wait.Wifi
    PushedPage(text(R.string.download_settings)) {
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally) {
            Card(Modifier.widthIn(max = 680.dp).fillMaxWidth().padding(start = PageMargin, end = PageMargin, top = 8.dp, bottom = 32.dp)) {
                SettingToggle(
                    text(R.string.wifi_only), text(if (waitingForWifi) R.string.wifi_only_waiting else R.string.wifi_only_hint), settings.wifiOnly,
                    {
                        settings.wifiOnly = it
                        model.session?.downloads?.wifiOnlyChanged()
                    },
                    "downloads.wifiOnly", emphasized = waitingForWifi,
                )
                Hairline()
                SettingToggle(
                    text(R.string.remove_when_finished), text(R.string.remove_when_finished_hint), settings.removeWhenFinished,
                    { settings.removeWhenFinished = it }, "downloads.removeWhenFinished",
                )
                Hairline()
                SettingToggle(
                    text(R.string.currently_reading_downloads), text(R.string.currently_reading_downloads_hint), settings.currentlyReading,
                    {
                        settings.currentlyReading = it
                        model.session?.downloads?.currentlyReadingChanged()
                    },
                    "downloads.currentlyReading",
                )
                Hairline()
                SettingToggle(
                    text(R.string.to_read_downloads), text(R.string.to_read_downloads_hint), settings.toReadCount > 0,
                    {
                        settings.toReadCount = if (it) ToReadDownloads.DEFAULT_COUNT else 0
                        model.session?.downloads?.toReadCountChanged()
                    },
                    "downloads.toRead",
                )
                if (settings.toReadCount > 0) {
                    ToReadCountStepper(settings.toReadCount) {
                        settings.toReadCount = it
                        model.session?.downloads?.toReadCountChanged()
                    }
                }
                Hairline()
                SettingToggle(
                    text(R.string.prefetch_covers), text(R.string.prefetch_covers_hint), model.prefetchesCovers,
                    { model.prefetchesCovers = it }, "downloads.prefetchCovers",
                )
            }
        }
    }
}
