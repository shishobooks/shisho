package com.shishobooks.shisho.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.GenericShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookDetail
import com.shishobooks.shisho.core.FileProgress
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ListenProgress
import com.shishobooks.shisho.core.PlayerPlace
import com.shishobooks.shisho.core.ProgressLeft
import com.shishobooks.shisho.core.ReadProgress

/** A Reading Status as the web app colors it (`ReadingStatusBookmark`). */
@Composable
fun statusColor(status: String): Color = when (status) {
    "currently_reading" -> Color(0xFF7C3AED)
    "paused" -> Color(0xFFF59E0B)
    "to_read" -> Color(0xFF0EA5E9)
    "read" -> Color(0xFF059669)
    "did_not_finish" -> Color(0xFFE11D48)
    "reference" -> Color(0xFF0D9488)
    else -> Theme.mutedForeground
}

/**
 * The one icon each Reading Status has wherever it shows, on a cover's
 * ribbon and beside its name, as the web's `ReadingStatusIcon`.
 */
fun statusIcon(status: String): Lucide = when (status) {
    "paused" -> Lucide.Pause
    "to_read" -> Lucide.Clock
    "read" -> Lucide.Check
    "did_not_finish" -> Lucide.X
    "reference" -> Lucide.Library
    else -> Lucide.BookOpen
}

/**
 * The ribbon bookmark hanging from a cover's top edge, colored and marked by
 * Reading Status, or showing how far through a Book being read is, as the
 * web app's gallery has it. What's around it says so to TalkBack.
 */
@Composable
fun ReadingStatusRibbon(status: String, progress: Double?, modifier: Modifier = Modifier, scale: Float = 1f) {
    val percent = progress?.takeIf { status == "currently_reading" }?.let(Format::percent)
    Box(
        modifier
            .width((if (percent == null) 24 else 28).dp * scale)
            .height(32.dp * scale)
            .shadow(2.dp, ribbon)
            .background(statusColor(status), ribbon)
            .clearAndSetSemantics {},
        Alignment.TopCenter,
    ) {
        if (percent == null) {
            FixedIcon(statusIcon(status), 13.dp * scale, Modifier.padding(top = 6.dp * scale), Color.White)
        } else {
            Text(percent, Modifier.padding(top = 6.dp * scale), Color.White, style = Type.geist(fixed(9.dp * scale)).bold.tabular, maxLines = 1, softWrap = false)
        }
    }
}

private val ribbon = GenericShape { size, _ ->
    lineTo(size.width, 0f)
    lineTo(size.width, size.height)
    lineTo(size.width / 2, size.height * 0.78f)
    lineTo(0f, size.height)
    close()
}

/** A Rating on a cover's bottom corner, as the web gallery's badge shows it. */
@Composable
fun CoverRatingBadge(units: Int, modifier: Modifier = Modifier) {
    Row(
        modifier.background(Theme.secondary, RoundedCornerShape(5.dp)).padding(horizontal = 5.dp, vertical = 1.dp).clearAndSetSemantics {},
        Arrangement.spacedBy(2.dp), Alignment.CenterVertically,
    ) {
        FixedIcon(Lucide.StarFill, 10.dp, tint = Theme.rating)
        Text(Format.rating(units), color = Theme.foreground, style = Type.geist(fixed(10.dp)).semibold.tabular)
    }
}

/**
 * How far through a File the user is, under its facts on its row: a thin
 * bar, the percentage, and the time, pages, or words left, as the web's row
 * has it. An audiobook's follows the player while it has the File, and
 * otherwise the Listen card ([listen]), and an ebook the Read card ([read])
 * is about follows the card, pages left exactly, so the two agree.
 */
@Composable
fun FileProgressLine(file: BookDetail.File, listen: ListenProgress?, read: ReadProgress?, modifier: Modifier = Modifier) {
    val player = LocalModel.current.session?.player
    val progress = shownProgress(file, listen, read) ?: return
    // At the speed it plays at, so the time left matches the Listen card's.
    val length = file.durationSeconds?.let { seconds -> player?.let { seconds / maxOf(it.rate(file.id), 0.1) } ?: seconds }
    val percent = Format.percent(progress)
    val pagesLeft = read?.takeIf { it.fileId == file.id && it.pageCount != null }?.pagesLeft?.toLong()
    val left = ProgressLeft.of(progress, length, file.pageCount, file.wordCount, pagesLeft)?.let { resources().progressLeft(it) }
    val spoken = if (left == null) percent else text(R.string.progress_left, percent, left)
    Column(modifier.clearAndSetSemantics { contentDescription = spoken }, Arrangement.spacedBy(4.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            ProgressBar(progress.toFloat(), Modifier.widthIn(max = 150.dp).weight(1f, fill = false))
            Text(percent, color = Theme.mutedForeground, style = Type.caption.tabular, maxLines = 1)
        }
        if (left != null) OneLine(left, color = Theme.mutedForeground, style = Type.caption.tabular)
    }
}

/**
 * How far through a File the user is, as its row shows it: the Read card's
 * place ([read]) for the ebook it's about, the player's while it has the
 * File, the Listen card's ([listen]) for the audiobook it's about, or the
 * place saved. Null with none, which is when there's no saved position to
 * clear.
 */
@Composable
fun shownProgress(file: BookDetail.File, listen: ListenProgress?, read: ReadProgress?): Double? {
    val player = LocalModel.current.session?.player
    val loaded = player?.file?.takeIf { it.fileId == file.id }
    val place = loaded?.let { PlayerPlace(it.fileId, player.position, it.duration) }
    return FileProgress.shown(file.id, FileTypes.isAudiobook(file.fileType), file.progress, listen, place, read)
}

/**
 * The mark on a cover whose Book has a File downloaded to this device, so
 * what plays and opens offline shows at a glance. The cell around it says
 * "Downloaded" to TalkBack.
 */
@Composable
fun CoverDownloadBadge(modifier: Modifier = Modifier) {
    Box(modifier.size(18.dp).background(Theme.secondary, CircleShape).clearAndSetSemantics {}, Alignment.Center) {
        FixedIcon(Lucide.ArrowDownToLine, 10.dp, tint = Theme.foreground)
    }
}

/**
 * The download badge's place while a Book's Files download: a ring the same
 * size, filling from 0 to 1, or turning while nothing is known yet. It gives
 * way to [CoverDownloadBadge] once they're here. The cell around it says how
 * far it has got to TalkBack.
 */
@Composable
fun CoverDownloadProgress(fraction: Double?, modifier: Modifier = Modifier) {
    val primary = Theme.primary
    val track = Theme.foreground.copy(alpha = 0.15f)
    val turning = if (fraction == null) {
        rememberInfiniteTransition(label = "coverRing").animateFloat(0f, 360f, infiniteRepeatable(tween(1000, easing = LinearEasing), RepeatMode.Restart), label = "turn").value
    } else {
        0f
    }
    val shown by animateFloatAsState((fraction ?: 0.25).toFloat().coerceIn(0.04f, 1f), tween(200), label = "fill")
    Canvas(modifier.size(18.dp).background(Theme.secondary, CircleShape).padding(3.dp).clearAndSetSemantics {}) {
        val stroke = 2.dp.toPx()
        val inset = Offset(stroke / 2, stroke / 2)
        val ring = Size(size.width - stroke, size.height - stroke)
        drawArc(track, 0f, 360f, false, inset, ring, style = Stroke(stroke))
        drawArc(primary, -90f + turning, 360f * shown, false, inset, ring, style = Stroke(stroke, cap = StrokeCap.Round))
    }
}
