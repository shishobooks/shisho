package com.shishobooks.shisho.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import androidx.compose.ui.unit.sp
import androidx.core.graphics.scale
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.CoverKey
import com.shishobooks.shisho.core.CoverOwner
import com.shishobooks.shisho.core.CoverShape
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** A File whose own cover a [Cover] shows. */
data class CoverFile(val id: Long, val fileType: String, val coverVersion: String)

/**
 * A cover from the cover cache, fading in once loaded: a Book's, as the
 * Library shows it, or one File's own, whose Book's cover stands in when it
 * has none. A Book with no cover gets one drawn from its title, so the grid
 * never shows a blank. onImage gets the cover once it shows.
 */
@Composable
fun Cover(
    book: BookSummary, width: Dp, modifier: Modifier = Modifier, file: CoverFile? = null,
    shape: Float = if (file != null) CoverShape.of(file.fileType) else CoverShape.of(book),
    large: Boolean = false, onImage: ((ImageBitmap) -> Unit)? = null,
) {
    val covers = LocalModel.current.session?.covers
    val key = if (file != null && file.coverVersion.isNotEmpty()) CoverKey(CoverOwner.File(file.id), file.coverVersion) else CoverKey(CoverOwner.Book(book.id), book.coverVersion)
    val size = CoverFiles.sizeFor(with(LocalDensity.current) { width.roundToPx() })
    val cached = remember(covers, key, size) { covers?.inMemory(key, size) }
    var image by remember(covers) { mutableStateOf(cached) }
    var loaded by remember(covers, key.owner) { mutableStateOf(false) }
    val showing by rememberUpdatedState(onImage)
    LaunchedEffect(covers, key, size) {
        if (cached != null) {
            image = cached
        } else if (covers != null) {
            image = covers.image(key, size)
            loaded = true
        }
        image?.let { showing?.invoke(it) }
    }
    // One in memory shows at once; one that loads fades in.
    val fade by animateFloatAsState(if (image != null) 1f else 0f, tween(if (cached != null) 0 else 250), label = "cover")
    Box(
        modifier
            .width(width)
            .height(width / shape)
            .shadow(if (large) 16.dp else 2.dp, Theme.shape)
            .clip(Theme.shape)
            .background(Theme.muted)
            .clearAndSetSemantics {},
    ) {
        val shown = image
        if (shown == null && (loaded || key.version.isEmpty())) DrawnCover(book.title, book.authors, width)
        if (shown != null) {
            Image(shown, contentDescription = null, Modifier.fillMaxSize().graphicsLayer { alpha = fade }, contentScale = ContentScale.Crop)
        }
        Box(Modifier.fillMaxSize().border(1.dp, Theme.border, Theme.shape))
    }
}

/**
 * A cover for a Book that has none: its title and authors on a quiet tint of
 * the primary color.
 */
@Composable
private fun DrawnCover(title: String, authors: String, width: Dp) {
    Box(
        Modifier
            .fillMaxSize()
            .background(Theme.card)
            .background(Brush.verticalGradient(listOf(Theme.primary.copy(alpha = 0.18f), Theme.primary.copy(alpha = 0.32f)))),
    ) {
        Image(
            painterResource(R.drawable.logo_mark), contentDescription = null,
            Modifier.align(Alignment.TopEnd).padding(width * 0.08f).size(width * 0.32f),
            colorFilter = ColorFilter.tint(Theme.primary.copy(alpha = 0.35f)),
        )
        // A cover doesn't grow with the text size, so neither does its text.
        Column(Modifier.align(Alignment.BottomStart).padding(width * 0.09f), Arrangement.spacedBy(4.dp)) {
            Text(title, style = Type.geist(fixed(max(11.dp, width * 0.11f))).bold, color = Theme.foreground, maxLines = 4, overflow = TextOverflow.Ellipsis)
            if (authors.isNotEmpty()) {
                Text(authors, style = Type.geist(fixed(max(9.dp, width * 0.075f))), color = Theme.mutedForeground, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** A text size that stays the same whatever the device's text size. */
@Composable
fun fixed(size: Dp) = with(LocalDensity.current) { size.toSp() }

/** A resource's first covers, fanned, as the web app's lists show them. */
@Composable
fun PreviewStack(books: List<BookSummary>, modifier: Modifier = Modifier, height: Dp = 54.dp) {
    val width = height * 2 / 3
    // Room for three, whatever the count, so the names beside the stacks
    // line up, as on the web.
    Box(modifier.width(width * 1.44f).height(height)) {
        if (books.isEmpty()) Box(Modifier.width(width).height(height).background(Theme.muted, RoundedCornerShape(4.dp)))
        books.take(3).withIndex().reversed().forEach { (index, book) ->
            Box(Modifier.offset(x = width * 0.22f * index).height(height).clipToBounds()) { Cover(book, width) }
        }
    }
}

/**
 * The color a cover washes its page with: its average, worked out off the
 * main thread.
 */
suspend fun averageColor(image: ImageBitmap): Color = withContext(Dispatchers.Default) {
    val small = image.asAndroidBitmap().scale(8, 8)
    val pixels = IntArray(64).also { small.getPixels(it, 0, 8, 0, 0, 8, 8) }
    fun mean(shift: Int) = pixels.sumOf { (it shr shift) and 0xFF } / pixels.size
    Color(mean(16), mean(8), mean(0))
}

/** The cover's color, washed from the top and fading into the page. */
@Composable
fun coverWash(tint: Color?): Brush {
    val color = tint ?: Theme.primary
    val strong by animateFloatAsState(if (tint == null) 0.08f else 0.42f, tween(500), label = "wash")
    return Brush.verticalGradient(0f to color.copy(alpha = strong), 0.55f to color.copy(alpha = strong * 0.38f), 1f to color.copy(alpha = 0f))
}
