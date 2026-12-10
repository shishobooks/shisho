package com.shishobooks.shisho.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookDetail
import com.shishobooks.shisho.core.CoverShape
import com.shishobooks.shisho.core.FileChapter
import com.shishobooks.shisho.core.FileProgress
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ReaderTypes
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.book as readBook
import com.shishobooks.shisho.core.download as readDownload
import com.shishobooks.shisho.core.fileChapters
import com.shishobooks.shisho.core.languageName
import com.shishobooks.shisho.core.listenProgress
import java.text.DateFormat
import java.time.OffsetDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.time.format.FormatStyle
import java.util.Date

/**
 * A File's own page, as the web's: its cover, name, the Book it's from, its
 * narrators and facts, what edition it is, its chapters, and where it sits
 * on disk. It's all in the device's copy, so it works offline.
 */
@Composable
fun FileScreen(bookId: Long, fileId: Long) {
    val found by observed("book", bookId) { Read(readBook(it, bookId)) }
    val chapters by observed("chapters", fileId) { fileChapters(it, fileId) }
    val download by observed("download", fileId) { Read(readDownload(it, fileId)) }
    val deviceId = LocalModel.current.session?.account?.deviceId.orEmpty()
    val listen by observed("listen", bookId, fileId, deviceId) { Read(listenProgress(it, bookId, fileId, ownDeviceId = deviceId)) }
    val book = found?.value
    val file = book?.files?.firstOrNull { it.id == fileId }
    var tint by remember { mutableStateOf<Color?>(null) }
    var clearing by rememberSaveable { mutableStateOf(false) }

    // Its menu clears the saved place, when there's one to clear.
    val canClear = file != null && FileProgress.hasSavedPlace(file.id, file.progress, listen?.value)
    val pages = file?.pageCount?.toInt() ?: 0
    val hasGrid = file != null && file.fileType in ReaderTypes.pageBased && pages > 0
    val grid = rememberFilePageGrid(fileId, pages, download, hasGrid)
    // Lazy, so a long File's page grid builds only the rows near the screen.
    LazyCoverPage(file?.label.orEmpty(), rememberLazyListState(), tint, { if (canClear) FileMenu { clearing = true } }) { width ->
        when {
            file != null -> {
                item("file.top") {
                    Column(Modifier.width(width)) {
                        FileHero(book, file) { tint = it }
                        FileActions(file.id, file.label, FileTypes.isKnown(file.fileType), download?.value, Modifier.padding(top = 20.dp))
                        listen?.value?.let {
                            val available = LocalModel.current.canOpen(it.fileId)
                            ListenCard(it, Modifier.padding(top = 22.dp).needsConnection(available), available)
                        }
                        val edition = editionRows(file)
                        if (edition.isNotEmpty()) Rows(edition, Modifier.padding(top = 24.dp))
                        // Between the edition and the chapters, as the web places it.
                        if (hasGrid) Heading(resources().pages(pages.toLong()))
                    }
                }
                if (hasGrid) filePageGrid(grid, width)
                item("file.rest") {
                    Column(Modifier.width(width)) {
                        Chapters(file, chapters.orEmpty())
                        Heading(text(R.string.on_disk))
                        Rows(diskRows(file), Modifier.testTag("file.disk"))
                    }
                }
            }
            found != null -> item("file.gone") { EmptyNotice(text(R.string.file_gone), Lucide.FileX, Modifier.padding(top = 80.dp)) }
        }
    }
    if (clearing && file != null) ClearPositionDialog(file.id, file.label) { clearing = false }
}

/** The File page's menu, in its bar. */
@Composable
private fun FileMenu(clear: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        BarButton(Lucide.Ellipsis, text(R.string.more), { open = true }, Modifier.testTag("file.menu"))
        ChoiceMenu(open, { open = false }) {
            MenuItem(
                text(R.string.clear_saved_position), "file.clearPosition",
                {
                    open = false
                    clear()
                },
                Lucide.RotateCcw,
            )
        }
    }
}

@Composable
private fun FileHero(book: BookDetail, file: BookDetail.File, onTint: (Color) -> Unit) {
    val model = LocalModel.current
    val resources = resources()
    val supplement = file.fileRole == "supplement"
    // A supplement is the lesser File, so its picture is smaller, and an
    // audiobook's square cover is drawn a little wider than a book's.
    val width = when {
        supplement -> 120.dp
        FileTypes.isAudiobook(file.fileType) -> if (Theme.tablet) 240.dp else 190.dp
        else -> if (Theme.tablet) 220.dp else 170.dp
    }
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        HeroCover(book.summary, width, CoverShape.of(file.fileType), file = CoverFile(file.id, file.fileType, file.coverVersion), onTint = onTint)
        Text(
            file.label, Modifier.padding(top = 20.dp).testTag("file.title").semantics { heading() },
            style = Type.title.bold.copy(letterSpacing = (-0.4).sp, lineHeight = 34.sp), textAlign = TextAlign.Center,
        )
        val (from, by) = text(if (supplement) R.string.supplement_to else R.string.from) to text(R.string.by_after)
        Text(
            linkedText {
                muted(from)
                link(book.summary.title, Route.Book(book.summary), model::returnTo)
                // Each author once by name, without roles, as the web's File
                // page names them.
                val authors = book.authors.distinctBy { it.personId }
                if (!supplement && authors.isNotEmpty()) {
                    muted(by)
                    links(authors.map { Route.Resource(ResourceKind.Person, it.personId, it.name) to it.name })
                }
            },
            Modifier.padding(top = 8.dp).testTag("file.from"), style = Type.callout, textAlign = TextAlign.Center,
        )
        Narrators(file, Modifier.padding(top = 4.dp).testTag("file.narrators"), Type.callout, TextAlign.Center)
        val facts = listOfNotNull(
            file.durationSeconds?.takeIf { it > 0 }?.let(Format::duration),
            file.pageCount?.takeIf { it > 0 }?.let(resources::pages),
            file.wordCount?.takeIf { it > 0 }?.let(resources::words),
            file.codec,
            file.bitrate?.takeIf { it > 0 }?.let(Format::bitrate),
            fileSize(file.sizeBytes),
        ).joinToString(" · ")
        Box(Modifier.padding(top = 10.dp).semantics(mergeDescendants = true) {}) { Facts(file, facts, centered = true) }
    }
}

// Chapters

@Composable
private fun Chapters(file: BookDetail.File, chapters: List<FileChapter>) {
    // A supplement rarely has chapters, so it shows them only when it does.
    if (file.fileRole == "supplement" && chapters.isEmpty()) return
    Heading(if (chapters.isEmpty()) text(R.string.chapters_heading) else countOf(R.plurals.chapters, chapters.size))
    Card(Modifier.testTag("file.chapters").fillMaxWidth()) {
        if (chapters.isEmpty()) {
            Box(Modifier.fillMaxWidth().heightIn(min = 72.dp), Alignment.Center) { Text(text(R.string.no_chapters), color = Theme.mutedForeground, style = Type.subheadline) }
        } else {
            // As tall as the chapters up to a bound, as on the web, then
            // scrolling within it: a long list would push the rest of the
            // page far down. Lazy, since an EPUB can have thousands.
            LazyColumn(Modifier.testTag("file.chapters.list").heightIn(max = 460.dp)) {
                itemsIndexed(chapters, key = { _, chapter -> chapter.id }) { index, chapter ->
                    if (index > 0) Hairline()
                    ChapterRow(file, chapter)
                }
            }
        }
    }
}

/**
 * One of the File's chapters: an audiobook's plays from its start, and a
 * comic's or PDF's says which page it starts on. An EPUB's are indented
 * under the chapters they belong to.
 */
@Composable
private fun ChapterRow(file: BookDetail.File, chapter: FileChapter) {
    val seconds = chapter.startSeconds?.takeIf { FileTypes.isAudiobook(file.fileType) }
    if (seconds != null) {
        AudioChapterRow(file, chapter, seconds)
        return
    }
    val page = chapter.startPage?.takeIf { file.fileType == "cbz" || file.fileType == "pdf" }
    // How deep it sits, which the indent shows on screen.
    val level = if (chapter.depth > 0) text(R.string.level, chapter.depth + 1) else null
    Row(
        Modifier
            .testTag("file.chapter")
            .semantics(mergeDescendants = true) { if (level != null) stateDescription = level }
            .fillMaxWidth()
            .heightIn(min = 46.dp)
            .padding(start = 14.dp + 16.dp * chapter.depth.coerceAtMost(6), end = 14.dp, top = 12.dp, bottom = 12.dp),
        Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
    ) {
        Text(chapter.title, Modifier.weight(1f), style = Type.subheadline)
        if (page != null) Text(text(R.string.page_number, (page + 1).toInt()), color = Theme.mutedForeground, style = Type.footnote.tabular)
    }
}

/** An audiobook's chapter, which plays the File from the chapter's start. */
@Composable
private fun AudioChapterRow(file: BookDetail.File, chapter: FileChapter, seconds: Double) {
    val model = LocalModel.current
    val clock = Format.clock(seconds)
    val hint = text(R.string.plays_from_chapter)
    val play = { model.listen(file.id, seconds) }
    Row(
        Modifier
            .testTag("file.chapter")
            // Cleared on the row itself, so the one node holds both its id
            // and its words (mobile/AGENTS.md).
            .clearAndSetSemantics {
                contentDescription = chapter.title
                stateDescription = clock
                role = Role.Button
                onClick(hint) {
                    play()
                    true
                }
            }
            .clickable(onClick = play)
            .fillMaxWidth()
            .heightIn(min = 46.dp)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
    ) {
        Text(chapter.title, Modifier.weight(1f), style = Type.subheadline)
        Icon(Lucide.Play, 14.dp, tint = Theme.mutedForeground)
        Text(clock, color = Theme.mutedForeground, style = Type.footnote.copy(fontFamily = Theme.geistMono))
    }
}

/** A section's quiet heading, as the web's File page heads its sections. */
@Composable
private fun Heading(label: String) {
    Text(label, Modifier.padding(top = 32.dp, bottom = 10.dp).semantics { heading() }, Theme.mutedForeground, style = Type.subheadline)
}

// Rows

private data class FactRow(
    val label: String, val value: String, val url: String? = null, val route: Route? = null,
    val monospaced: Boolean = false, val muted: Boolean = false, val tag: String? = null,
)

@Composable
private fun Rows(rows: List<FactRow>, modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val open = webOpener()
    Column(modifier, Arrangement.spacedBy(12.dp)) {
        rows.forEach { row ->
            LabeledRow(row.label, 104.dp, Modifier.semantics(mergeDescendants = true) {}) {
                val style = if (row.monospaced) Type.subheadline.copy(fontFamily = Theme.geistMono) else Type.subheadline
                val follow = row.route?.let { { model.push(it) } } ?: row.url?.let { { open(it) } }
                if (follow != null) {
                    Text(
                        row.value, Modifier.testTag(row.tag ?: "file.url").clickable(role = Role.Button, onClick = follow),
                        style = style.copy(textDecoration = TextDecoration.Underline),
                    )
                } else {
                    SelectionContainer { Text(row.value, color = if (row.muted) Theme.mutedForeground else Theme.foreground, style = style) }
                }
            }
        }
    }
}

/**
 * What edition the File is, as the web's File page lists it under its name:
 * publisher, release date, language, Reading Direction, abridged,
 * identifiers, and its URL.
 */
@Composable
private fun editionRows(file: BookDetail.File): List<FactRow> = buildList {
    file.publisher?.let { name ->
        // To the Publisher's page, as the web links it.
        add(FactRow(text(R.string.label_publisher), name, route = file.publisherId?.let { Route.Resource(ResourceKind.Publisher, it, name) }, tag = "file.publisher"))
    }
    file.releaseDate?.let { add(FactRow(text(R.string.label_released), day(it))) }
    file.language?.let { add(FactRow(text(R.string.label_language), languageName(it))) }
    // Left to right is how nearly every book runs, so only right to left
    // says something.
    if (file.readingDirection == "rtl") add(FactRow(text(R.string.label_reading_direction), text(R.string.right_to_left)))
    // Audiobooks were often sold abridged, so an M4B always says which.
    if (FileTypes.isAudiobook(file.fileType) || file.abridged == true) {
        val abridged = when (file.abridged) {
            true -> R.string.yes
            false -> R.string.no
            null -> R.string.unknown
        }
        add(FactRow(text(R.string.label_abridged), text(abridged)))
    }
    file.identifiers.forEach { add(FactRow(identifierName(it.type), it.value, monospaced = true)) }
    file.url?.let { url ->
        // Android matches a scheme in lowercase only.
        val web = url.toUri().normalizeScheme().takeIf { it.scheme == "https" || it.scheme == "http" }
        add(FactRow(text(R.string.label_url), web?.host?.removePrefix("www.") ?: url, url = web?.toString(), tag = "file.url"))
    }
}

/** Where the File sits and its format's technical facts, as the web's On disk section lists them. */
@Composable
private fun diskRows(file: BookDetail.File): List<FactRow> {
    val resources = resources()
    return buildList {
        add(FactRow(text(R.string.label_format), FileTypes.label(file.fileType)))
        add(FactRow(text(R.string.label_size), fileSize(file.sizeBytes)))
        file.pageCount?.takeIf { it > 0 }?.let { add(FactRow(text(R.string.label_pages), resources.pages(it))) }
        file.durationSeconds?.takeIf { it > 0 }?.let { add(FactRow(text(R.string.label_duration), Format.duration(it))) }
        // Exact here, where the web gives it on hover.
        file.wordCount?.takeIf { it > 0 }?.let { add(FactRow(text(R.string.label_words), resources.exactWords(it))) }
        file.codec?.let { add(FactRow(text(R.string.label_codec), it)) }
        file.bitrate?.takeIf { it > 0 }?.let { add(FactRow(text(R.string.label_bitrate), Format.bitrate(it))) }
        if (file.filepath.isNotEmpty()) {
            add(FactRow(text(R.string.label_file), file.filepath.substringAfterLast('/'), monospaced = true))
            add(FactRow(text(R.string.label_folder), file.filepath.substringBeforeLast('/', "").ifEmpty { "/" }, monospaced = true, muted = true))
        }
        file.modifiedAt?.let { add(FactRow(text(R.string.label_modified), moment(it))) }
        file.addedAt?.let { add(FactRow(text(R.string.label_added), moment(it))) }
    }
}

/** A release date is a day, read in UTC as the web reads it. */
private fun day(date: String): String = try {
    OffsetDateTime.parse(date).withOffsetSameInstant(ZoneOffset.UTC).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM))
} catch (_: DateTimeParseException) {
    date
}

/** A moment as the File page and Bookmarks show it: the date, and the time to the minute. */
internal fun moment(seconds: Double): String = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date((seconds * 1000).toLong()))
