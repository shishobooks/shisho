package com.shishobooks.shisho.ui

import androidx.compose.runtime.Composable
import com.shishobooks.shisho.R

/** Reading Stats, from Home. A placeholder: the Reading Stats screen takes this file's place. */
@Composable
fun ReadingStatsScreen() {
    PushedPage(text(R.string.reading_stats)) {
        EmptyNotice(text(R.string.reading_stats), Lucide.ChartColumn)
    }
}
