package com.shishobooks.shisho.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.ExperimentalTextApi
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R

/**
 * The web app's design language (`app/index.css`): its colors, its typeface,
 * Geist, scaled with the device's text size, and its shapes, as the iOS app
 * has them. Navigation stays Android's own; every visual comes from here.
 */
object Theme {
    private val colors: Colors @Composable @ReadOnlyComposable get() = LocalColors.current

    val primary: Color @Composable @ReadOnlyComposable get() = colors.primary
    val primaryForeground: Color @Composable @ReadOnlyComposable get() = colors.primaryForeground
    val background: Color @Composable @ReadOnlyComposable get() = colors.background
    val foreground: Color @Composable @ReadOnlyComposable get() = colors.foreground
    val card: Color @Composable @ReadOnlyComposable get() = colors.card
    val secondary: Color @Composable @ReadOnlyComposable get() = colors.secondary
    val muted: Color @Composable @ReadOnlyComposable get() = colors.muted
    val mutedForeground: Color @Composable @ReadOnlyComposable get() = colors.mutedForeground
    val border: Color @Composable @ReadOnlyComposable get() = colors.border
    val input: Color @Composable @ReadOnlyComposable get() = colors.input
    val destructive: Color @Composable @ReadOnlyComposable get() = colors.destructive

    /** The web's chart colors, which its filter sections and chips are marked with. */
    val chart1: Color @Composable @ReadOnlyComposable get() = colors.chart1
    val chart2: Color @Composable @ReadOnlyComposable get() = colors.chart2
    val chart5: Color @Composable @ReadOnlyComposable get() = colors.chart5

    /**
     * The web's series palette for Reading Stats (`--chart-series-1` to
     * `-3`): purple, magenta, and orange. `app/utils/appParity.test.ts`
     * checks these match the web's.
     */
    val chartSeries1: Color @Composable @ReadOnlyComposable get() = colors.chartSeries1
    val chartSeries2: Color @Composable @ReadOnlyComposable get() = colors.chartSeries2
    val chartSeries3: Color @Composable @ReadOnlyComposable get() = colors.chartSeries3
    /** What the web reader's search marks a match with: Tailwind yellow-300, or yellow-700 in Dark Mode. */
    val searchMatch: Color @Composable @ReadOnlyComposable get() = if (colors == dark) Color(0xFFA16207) else Color(0xFFFDE047)

    /** The web app's Rating stars, the same in light and dark. */
    val rating = Color(0xFFFBBF24)

    /** What the web's Rating filter marks with. */
    val ratingStrong = Color(0xFFF59E0B)

    /** Covers and inputs, as the web app rounds them. */
    val shape = RoundedCornerShape(8.dp)
    val rowShape = RoundedCornerShape(10.dp)
    val controlShape = RoundedCornerShape(12.dp)
    val cardShape = RoundedCornerShape(14.dp)

    @Immutable
    internal data class Colors(
        val primary: Color, val primaryForeground: Color, val background: Color, val foreground: Color, val card: Color,
        val secondary: Color, val muted: Color, val mutedForeground: Color, val border: Color, val input: Color, val destructive: Color,
        val chart1: Color, val chart2: Color, val chart5: Color,
        val chartSeries1: Color, val chartSeries2: Color, val chartSeries3: Color,
    )

    internal val light = Colors(
        primary = Color(0xFF6159E1), primaryForeground = Color(0xFFFAFAFA), background = Color(0xFFFFFFFF), foreground = Color(0xFF0A0A0A),
        card = Color(0xFFFFFFFF), secondary = Color(0xFFEBEBEB), muted = Color(0xFFF5F5F5), mutedForeground = Color(0xFF737373),
        border = Color(0xFFE5E5E5), input = Color(0xFFE5E5E5), destructive = Color(0xFFC2272D),
        chart1 = Color(0xFFF54A00), chart2 = Color(0xFF009689), chart5 = Color(0xFFFE9A00),
        chartSeries1 = Color(0xFF4F42C9), chartSeries2 = Color(0xFFD446A1), chartSeries3 = Color(0xFFD37812),
    )

    internal val dark = Colors(
        primary = Color(0xFFABB1FF), primaryForeground = Color(0xFF0A0A0A), background = Color(0xFF121212), foreground = Color(0xFFFAFAFA),
        card = Color(0xFF1B1B1B), secondary = Color(0xFF222222), muted = Color(0xFF222222), mutedForeground = Color(0xFFA1A1A1),
        border = Color(0x1AFFFFFF), input = Color(0x24FFFFFF), destructive = Color(0xFFFF6467),
        chart1 = Color(0xFF1447E6), chart2 = Color(0xFF00BC7D), chart5 = Color(0xFFFF2056),
        chartSeries1 = Color(0xFF7474EF), chartSeries2 = Color(0xFFE652A3), chartSeries3 = Color(0xFFD27908),
    )

    @OptIn(ExperimentalTextApi::class)
    val geist = FontFamily(
        listOf(400, 500, 600, 700, 800).map { weight ->
            Font(R.font.geist, FontWeight(weight), variationSettings = FontVariation.Settings(FontVariation.weight(weight)))
        },
    )
    val geistMono = FontFamily(Font(R.font.geist_mono))

    /** Cuts of the web logo's fonts holding only "SHISHO" and "司書". */
    val wordmark = FontFamily(Font(R.font.shisho_wordmark))
    val wordmarkJp = FontFamily(Font(R.font.shisho_wordmark_jp))

    /** The user's text is large enough that rows stack and grids widen, as at iOS's accessibility sizes. */
    val largeText: Boolean @Composable @ReadOnlyComposable get() = LocalDensity.current.fontScale >= 1.5f

    /** A tablet, or a foldable opened out, whichever way it's held. */
    val tablet: Boolean @Composable @ReadOnlyComposable get() = LocalConfiguration.current.smallestScreenWidthDp >= 600
}

private val LocalColors = staticCompositionLocalOf { Theme.light }

/** Geist at the sizes the iOS app's text styles have, growing with the device's text size. */
object Type {
    val title = geist(28.sp)
    val title2 = geist(22.sp)
    val title3 = geist(20.sp)
    val headline = geist(17.sp)
    val body = geist(16.sp)
    val callout = geist(16.sp)
    val subheadline = geist(15.sp)
    val footnote = geist(13.sp)
    val caption = geist(12.sp)
    val caption2 = geist(11.sp)

    fun geist(size: TextUnit) = TextStyle(fontFamily = Theme.geist, fontSize = size, letterSpacing = 0.sp)
}

val TextStyle.medium: TextStyle get() = copy(fontWeight = FontWeight.Medium)
val TextStyle.semibold: TextStyle get() = copy(fontWeight = FontWeight.SemiBold)
val TextStyle.bold: TextStyle get() = copy(fontWeight = FontWeight.Bold)

/** Digits all the same width, so a number that changes doesn't move what's beside it. */
val TextStyle.tabular: TextStyle get() = copy(fontFeatureSettings = "tnum")

@Composable
fun ShishoTheme(content: @Composable () -> Unit) {
    val dark = isSystemInDarkTheme()
    val colors = if (dark) Theme.dark else Theme.light
    // What Material draws itself, such as menus, sheets, and dialogs, in the
    // same colors.
    val scheme = remember(dark) {
        val base = if (dark) darkColorScheme() else lightColorScheme()
        base.copy(
            primary = colors.primary, onPrimary = colors.primaryForeground,
            primaryContainer = colors.primary, onPrimaryContainer = colors.primaryForeground,
            secondary = colors.primary, onSecondary = colors.primaryForeground,
            secondaryContainer = colors.primary.copy(alpha = 0.14f), onSecondaryContainer = colors.primary,
            background = colors.background, onBackground = colors.foreground,
            surface = colors.background, onSurface = colors.foreground,
            surfaceVariant = colors.muted, onSurfaceVariant = colors.mutedForeground,
            surfaceContainerLowest = colors.background, surfaceContainerLow = colors.background,
            surfaceContainer = colors.card, surfaceContainerHigh = colors.card, surfaceContainerHighest = colors.muted,
            surfaceTint = Color.Transparent, outline = colors.border, outlineVariant = colors.border, error = colors.destructive,
        )
    }
    val type = remember {
        Typography().let { base ->
            base.copy(
                bodyLarge = Type.body, bodyMedium = Type.subheadline, bodySmall = Type.footnote,
                labelLarge = Type.subheadline.medium, labelMedium = Type.caption.medium, labelSmall = Type.caption2.medium,
                titleLarge = Type.title3.semibold, titleMedium = Type.headline.semibold, titleSmall = Type.subheadline.semibold,
                headlineSmall = Type.title2.semibold, headlineMedium = Type.title.semibold,
            )
        }
    }
    MaterialTheme(colorScheme = scheme, typography = type) {
        CompositionLocalProvider(
            LocalColors provides colors,
            LocalContentColor provides colors.foreground,
            LocalTextStyle provides Type.body,
            content = content,
        )
    }
}
