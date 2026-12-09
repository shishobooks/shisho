package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ReadProgress

/**
 * Variant E's read bar on a Book's page: the primary action for a Book with
 * an ebook, beside the listen bar when it also has an audiobook, as
 * [ListenCard] draws it: the chapter, the pages left in the book, how far
 * through, and its fill as far as the user is. It opens the reader.
 */
@Composable
fun ReadCard(progress: ReadProgress, modifier: Modifier = Modifier, enabled: Boolean = true) {
    val model = LocalModel.current
    val resources = resources()
    val pages = progress.pageCount
    val left = progress.pagesLeft
    val started = progress.started
    val finished = progress.finished
    val title = text(
        when {
            finished -> R.string.read_again
            started -> R.string.continue_reading
            else -> R.string.read
        },
    )
    // Which ebook this opens, when the Book has more than one.
    val fileName = progress.fileName.takeIf { progress.ebookCount > 1 && it.isNotEmpty() }
    // The chapter the reader last showed, on a line of its own so a long name can't push the rest out of view.
    val chapter = progress.chapter.takeIf { started && !finished }
    val size = fileSize(progress.sizeBytes)
    val detail = when {
        finished -> text(R.string.finished)
        !started -> listOfNotNull(
            pages?.let { resources.pages(it.toLong()) } ?: progress.wordCount?.takeIf { it > 0 }?.let(resources::words),
            size.takeIf { progress.sizeBytes > 0 },
        ).joinToString(" · ").ifEmpty { null }
        // The book's pages: the chapter, on the line above, would read as the one counted otherwise.
        else -> left?.let { resources.getQuantityString(R.plurals.pages_left_in_book, it, it) }
    }
    val percent = Format.percent(progress.percentage).takeIf { started && !finished }
    val spoken = listOf(title) + listOfNotNull(fileName, chapter, percent, detail)
    ProgressCard(
        "book.read", spoken.joinToString(", "), { model.read(progress.fileId) }, modifier, enabled,
        fill = if (started && !finished) progress.percentage else 0.0, title = title,
        lines = listOfNotNull(fileName?.let { it to 2 }, chapter?.let { it to 1 }), detail = detail, percent = percent,
    ) {
        FixedIcon(if (finished) Lucide.RotateCcw else Lucide.BookOpen, 22.dp, tint = Theme.primaryForeground)
    }
}

/**
 * A File's read button beside its row on the Book's page, as
 * [FileListenButton] draws its own. available is whether it can open now,
 * which takes the server for one not downloaded.
 */
@Composable
fun FileReadButton(fileId: Long, label: String, available: Boolean) {
    val model = LocalModel.current
    Control(
        "file.read.$fileId", text(R.string.read_file, label), { model.read(fileId) }, Modifier.size(44.dp).needsConnection(available),
        enabled = available, shape = RoundedCornerShape(10.dp),
    ) {
        Box(Modifier.size(40.dp).background(Theme.primary.copy(alpha = 0.12f), RoundedCornerShape(10.dp)), Alignment.Center) {
            FixedIcon(Lucide.BookOpen, 18.dp, tint = Theme.primary)
        }
    }
}
